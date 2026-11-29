<script lang="ts">
	import Icon from '$lib/components/Icon.svelte';
	import { seatColor, seatDashed } from '$lib/seats';

	let { seat, name, winner = false, href = undefined }: { seat: number; name: string; winner?: boolean; href?: string } =
		$props();
</script>

<svelte:element
	this={href ? 'a' : 'span'}
	{href}
	class="inline-flex max-w-full items-center gap-1.5 rounded px-1.5 py-0.5 text-xs whitespace-nowrap {winner
		? 'bg-raised font-semibold text-ink ring-1 ring-warn/60'
		: 'text-muted'} {href ? 'hover:text-ink' : ''}"
>
	{#if /^agent-\d+$/.test(name)}
		<Icon path="agents/{name}" size={14} color={seatColor(seat)} />
	{:else}
		<span
			class="inline-block size-2.5 shrink-0 rounded-full {seatDashed(seat) ? 'ring-1 ring-ink ring-offset-1 ring-offset-panel' : ''}"
			style="background:{seatColor(seat)}"
		></span>
	{/if}
	<span class="truncate">{name}</span>
	{#if winner}<span aria-label="winner">★</span>{/if}
</svelte:element>
