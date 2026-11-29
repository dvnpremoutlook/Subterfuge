"""Checks for the trainer's data side (no GPU). Run: python3 python/rl/test_grpo.py"""
import math
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import grpo_train as T  # noqa: E402


def test_advantages():
    a = T.advantages([1.0, 0.0, 0.5, 0.5])
    assert abs(sum(a)) < 1e-9, a
    assert a[0] > 0 > a[1] and abs(a[2]) < 1e-9
    sd = math.sqrt(sum((x - 0.5) ** 2 for x in [1, 0, .5, .5]) / 4)
    assert abs(a[0] - 0.5 / (sd + 1e-4)) < 1e-9
    assert all(abs(x) <= 3 for x in T.advantages([0, 0, 0, 0, 0, 0, 0, 0, 0, 100]))


def test_examples_skip_flat_groups_and_keep_invalid_text():
    g = lambda gid, rewards, std: dict(id=gid, prompt=[{"role": "user", "content": "s"}], mean=sum(rewards) / len(rewards), std=std,
                                        candidates=[dict(text=f"t{i}", reward=r, reasoning="why") for i, r in enumerate(rewards)])
    flat = g(1, [0.3, 0.3, 0.3], 0.0)
    good = g(2, [0.1, 0.9, -0.1], 0.4)
    good["candidates"][2]["error"] = "unparseable"
    good["candidates"].append(dict(text="", reward=-0.1))  # failed request: nothing to train on
    exs, skipped = T.examples([flat, good], 0.02, True)
    assert skipped == 1 and len(exs) == 3, (skipped, len(exs))
    assert exs[1]["advantage"] > 0 > exs[2]["advantage"]
    assert exs[0]["completion"] == {"role": "assistant", "content": "t0", "thinking": "why"}
    exs, _ = T.examples([good], 0.02, False)
    assert "thinking" not in exs[0]["completion"]


def test_completion_mask():
    assert T.completion_mask([1, 2, 3, 4, 5], [1, 2, 3, 9]) == 3
    assert T.completion_mask([1, 2], [1, 2, 3]) == 2


if __name__ == "__main__":
    for name, fn in list(globals().items()):
        if name.startswith("test_"):
            fn()
            print("ok", name)
