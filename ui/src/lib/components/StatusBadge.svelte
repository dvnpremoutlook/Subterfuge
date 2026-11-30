<script lang="ts">
	let { status }: { status: string } = $props();
	const style: Record<string, string> = {
		running: 'text-accent border-accent/50',
		queued: 'text-muted border-line',
		paused: 'text-warn border-warn/50',
		done: 'text-good border-good/40',
		failed: 'text-bad border-bad/50',
		cancelled: 'text-faint border-line'
	};
	const icon: Record<string, string> = { running: '●', queued: '○', paused: '⏸', done: '✓', failed: '✕', cancelled: '–' };
</script>

<span class="inline-flex items-center gap-1 rounded-full border px-2 py-0.5 text-xs {style[status] ?? 'text-muted border-line'}">
	<span class={status === 'running' ? 'animate-pulse' : ''}>{icon[status] ?? '·'}</span>{status}
</span>
