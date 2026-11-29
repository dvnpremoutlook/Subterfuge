<script lang="ts">
	// An icon from static/art inlined as SVG, so it takes the text colour.
	import { iconSvg } from '$lib/icons';

	let { path, size = 16, color = undefined, title = undefined }: { path: string; size?: number; color?: string; title?: string } =
		$props();
	let svg = $state('');
	$effect(() => {
		let live = true;
		iconSvg(path).then((s) => live && (svg = s.replace(/width="24" height="24"/, `width="${size}" height="${size}"`)));
		return () => (live = false);
	});
</script>

{#if svg}<span class="inline-flex shrink-0 items-center" style:color style:width="{size}px" style:height="{size}px" {title} role={title ? 'img' : undefined} aria-label={title}>
	{@html svg}
</span>{/if}
