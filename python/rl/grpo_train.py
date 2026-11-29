"""GRPO trainer for the Tidebound LLM diplomat (LoRA on gpt-oss-20b).

Reads decision groups collected by RL jobs (table rl_groups: several sampled
candidate decisions per situation, each scored by playouts to the end of the
game), turns rewards into group-relative advantages, and updates a LoRA
adapter so candidates that beat their group become more likely.

    # inspect the data, no GPU needed
    python3 python/rl/grpo_train.py --dry-run

    # train the next adapter version, then convert it for llama-server
    python3 python/rl/grpo_train.py --llama-cpp ~/llama.cpp

Training is on-policy: by default it uses only untrained groups produced by
the current adapter version (v0 = the base model). Each run writes
adapters/v<N+1>/ (PEFT) and adapters/v<N+1>.gguf, records the version in the
adapters table and marks the groups it used.

Needs (training only): torch, unsloth, peft, and a llama.cpp checkout for
the GGUF conversion, run by a separate Python environment that has llama.cpp's
requirements (--convert-python / $CONVERT_PYTHON): llama.cpp pins older
transformers than Unsloth, so the two can't share one environment. The dry
run only needs psycopg.
"""
import argparse
import json
import math
import os
import random
import subprocess
import sys

import psycopg


def parse_args():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--db", default=os.environ.get("TIDE_DB", "postgres://tide@127.0.0.1:5432/tidebound"))
    ap.add_argument("--base-model", default="unsloth/gpt-oss-20b", help="Hugging Face id the adapter is trained on")
    ap.add_argument("--adapters", default="adapters", help="directory for adapter versions")
    ap.add_argument("--version", default=None, help="train on groups of this version (default: latest adapter, or v0)")
    ap.add_argument("--all-versions", action="store_true", help="also use older (off-policy) groups")
    ap.add_argument("--max-groups", type=int, default=400)
    ap.add_argument("--min-std", type=float, default=0.02, help="skip groups whose rewards barely differ")
    ap.add_argument("--max-seq", type=int, default=6144, help="drop samples longer than this many tokens")
    ap.add_argument("--lr", type=float, default=5e-6)
    ap.add_argument("--rank", type=int, default=16)
    ap.add_argument("--beta", type=float, default=0.02, help="KL penalty toward the base model (0 = off)")
    ap.add_argument("--groups-per-step", type=int, default=4, help="groups accumulated per optimizer step")
    ap.add_argument("--train-reasoning", action="store_true", default=True,
                    help="train on the model's reasoning as well as its answer (default on)")
    ap.add_argument("--no-train-reasoning", dest="train_reasoning", action="store_false")
    ap.add_argument("--llama-cpp", default=os.path.expanduser("~/llama.cpp"),
                    help="llama.cpp checkout, for convert_lora_to_gguf.py")
    ap.add_argument("--convert-python", default=os.environ.get("CONVERT_PYTHON", sys.executable),
                    help="Python that runs the GGUF converter: a separate environment with llama.cpp's "
                         "requirements, since they pin older transformers than Unsloth (default $CONVERT_PYTHON)")
    ap.add_argument("--dry-run", action="store_true", help="load and summarise the data, no training")
    ap.add_argument("--export", default=None, help="write the training examples as JSONL")
    ap.add_argument("--seed", type=int, default=1)
    return ap.parse_args()


# ---------------------------------------------------------------- data

def current_version(conn):
    row = conn.execute("SELECT max(version) FROM adapters").fetchone()
    return row[0] or 0


def load_groups(conn, version, all_versions, limit):
    q = """SELECT id, agent, version, prompt, candidates, reward_mean, reward_std
           FROM rl_groups WHERE trained_in IS NULL"""
    args = []
    if not all_versions:
        q += " AND version = %s"
        args.append(f"v{version}")
    q += " ORDER BY id LIMIT %s"
    args.append(limit)
    rows = conn.execute(q, args).fetchall()
    return [dict(id=r[0], agent=r[1], version=r[2], prompt=r[3], candidates=r[4], mean=r[5], std=r[6]) for r in rows]


def advantages(rewards, eps=1e-4, clip=3.0):
    """GRPO advantage: reward relative to the group, in group standard deviations."""
    m = sum(rewards) / len(rewards)
    sd = math.sqrt(sum((r - m) ** 2 for r in rewards) / len(rewards))
    return [max(-clip, min(clip, (r - m) / (sd + eps))) for r in rewards]


def examples(groups, min_std, train_reasoning):
    """One example per candidate with text, carrying its advantage."""
    out, skipped = [], 0
    for g in groups:
        cands = [c for c in g["candidates"] if c.get("text")]
        if len(cands) < 2 or g["std"] < min_std:
            skipped += 1
            continue
        advs = advantages([c["reward"] for c in cands])
        for c, a in zip(cands, advs):
            msg = {"role": "assistant", "content": c["text"]}
            if train_reasoning and c.get("reasoning"):
                msg["thinking"] = c["reasoning"]
            out.append(dict(group=g["id"], prompt=g["prompt"], completion=msg, advantage=a, reward=c["reward"]))
    return out, skipped


def summarise(groups, exs, skipped, version):
    print(f"version v{version}: {len(groups)} untrained groups, {skipped} skipped (no reward spread), "
          f"{len(groups) - skipped} usable, {len(exs)} candidate examples")
    if not exs:
        return
    gain = [max(c["reward"] for c in g["candidates"]) - g["mean"] for g in groups]
    print(f"  mean reward {sum(g['mean'] for g in groups) / len(groups):.3f}, "
          f"best-of-group gain {sum(gain) / len(gain):+.3f}")
    advs = sorted(e["advantage"] for e in exs)
    print(f"  advantages: min {advs[0]:+.2f}  median {advs[len(advs) // 2]:+.2f}  max {advs[-1]:+.2f}")
    toks = sorted((len(json.dumps(e["prompt"])) + len(json.dumps(e["completion"]))) / 3.5 for e in exs)
    print(f"  tokens per example (approx.): median {toks[len(toks) // 2]:.0f}  max {toks[-1]:.0f}")
    invalid = sum(1 for g in groups for c in g["candidates"] if c.get("error"))
    print(f"  candidates the game could not use: {invalid}")


# ---------------------------------------------------------------- training

def completion_mask(full_ids, prompt_ids):
    """Number of leading tokens shared with the prompt; the rest is the completion."""
    n = 0
    for a, b in zip(full_ids, prompt_ids):
        if a != b:
            break
        n += 1
    return n


def train(args, conn, version, exs, groups):
    import torch  # noqa: imported only when training
    from unsloth import FastLanguageModel

    random.seed(args.seed)
    torch.manual_seed(args.seed)
    parent_dir = os.path.join(args.adapters, f"v{version}") if version > 0 else None
    model, tok = FastLanguageModel.from_pretrained(args.base_model, max_seq_length=args.max_seq,
                                                   load_in_4bit=True, dtype=None)
    if parent_dir and os.path.isdir(parent_dir):
        from peft import PeftModel
        model = PeftModel.from_pretrained(model, parent_dir, is_trainable=True)
    else:
        # Attention projections only: they convert cleanly to GGUF LoRA for llama-server.
        model = FastLanguageModel.get_peft_model(model, r=args.rank, lora_alpha=2 * args.rank, lora_dropout=0,
                                                 target_modules=["q_proj", "k_proj", "v_proj", "o_proj"],
                                                 use_gradient_checkpointing="unsloth", random_state=args.seed)
    model.train()
    opt = torch.optim.AdamW([p for p in model.parameters() if p.requires_grad], lr=args.lr, weight_decay=0.0)

    def encode(e):
        prompt = tok.apply_chat_template(e["prompt"], add_generation_prompt=True, tokenize=True)
        full = tok.apply_chat_template(e["prompt"] + [e["completion"]], tokenize=True)
        start = completion_mask(full, prompt)
        if len(full) > args.max_seq or start >= len(full):
            return None
        return torch.tensor([full], device=model.device), start

    def seq_logprob(ids, start):
        logits = model(input_ids=ids).logits[:, :-1].float()
        lp = torch.log_softmax(logits, -1).gather(-1, ids[:, 1:, None]).squeeze(-1)
        return lp[:, start - 1:]

    by_group = {}
    for e in exs:
        by_group.setdefault(e["group"], []).append(e)
    order = list(by_group)
    random.shuffle(order)
    steps, losses, used = 0, [], []
    opt.zero_grad()
    for gi, gid in enumerate(order, 1):
        group_loss = 0.0
        for e in by_group[gid]:
            enc = encode(e)
            if enc is None:
                continue
            ids, start = enc
            lp = seq_logprob(ids, start)
            # policy gradient with the group baseline: raise good candidates, lower bad ones
            loss = -e["advantage"] * lp.mean()
            if args.beta > 0:
                with torch.no_grad(), model.disable_adapter():
                    ref = seq_logprob(ids, start)
                d = ref - lp  # k3 estimator of KL(policy || base)
                loss = loss + args.beta * (torch.exp(d) - d - 1).mean()
            (loss / (len(by_group[gid]) * args.groups_per_step)).backward()
            group_loss += float(loss)
        used.append(gid)
        losses.append(group_loss)
        if gi % args.groups_per_step == 0 or gi == len(order):
            torch.nn.utils.clip_grad_norm_(model.parameters(), 1.0)
            opt.step()
            opt.zero_grad()
            steps += 1
            print(f"step {steps}: groups {gi}/{len(order)}  loss {sum(losses[-args.groups_per_step:]):+.4f}", flush=True)

    new = version + 1
    out_dir = os.path.join(args.adapters, f"v{new}")
    os.makedirs(out_dir, exist_ok=True)
    model.save_pretrained(out_dir)
    gguf = os.path.join(args.adapters, f"v{new}.gguf")
    conv = os.path.join(args.llama_cpp, "convert_lora_to_gguf.py")
    if os.path.exists(conv):
        subprocess.run([args.convert_python, conv, out_dir, "--outfile", gguf, "--base-model-id", args.base_model], check=True)
    else:
        print(f"warning: {conv} not found; convert {out_dir} to GGUF before serving it", file=sys.stderr)
    gain = sum(max(c["reward"] for c in g["candidates"]) - g["mean"] for g in groups) / max(1, len(groups))
    metrics = dict(groups=len(used), examples=len(exs), steps=steps, mean_loss=sum(losses) / max(1, len(losses)),
                   mean_reward=sum(g["mean"] for g in groups) / max(1, len(groups)), best_of_group_gain=gain,
                   lr=args.lr, rank=args.rank, beta=args.beta)
    with conn.transaction():
        conn.execute("INSERT INTO adapters (version, base_model, parent, groups_used, steps, path, metrics) "
                     "VALUES (%s, %s, %s, %s, %s, %s, %s)",
                     (new, args.base_model, version or None, len(used), steps, os.path.abspath(gguf), json.dumps(metrics)))
        conn.execute("UPDATE rl_groups SET trained_in = %s WHERE id = ANY(%s)", (new, used))
    print(f"saved v{new}: {out_dir} and {gguf}")


def main():
    args = parse_args()
    with psycopg.connect(args.db) as conn:
        version = int(args.version.lstrip("v")) if args.version else current_version(conn)
        groups = load_groups(conn, version, args.all_versions, args.max_groups)
        exs, skipped = examples(groups, args.min_std, args.train_reasoning)
        summarise(groups, exs, skipped, version)
        if args.export:
            with open(args.export, "w") as f:
                for e in exs:
                    f.write(json.dumps(e) + "\n")
            print(f"wrote {len(exs)} examples to {args.export}")
        if args.dry_run:
            return
        if not exs:
            sys.exit("nothing to train on: run an RL job first (see the README)")
        train(args, conn, version, exs, groups)


if __name__ == "__main__":
    main()
