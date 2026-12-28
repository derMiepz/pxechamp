<script>
	// "← Machines" at the top of a subpage: the browser's back when we came from the list (keeps the
	// scroll position), else a plain link.
	import { afterNavigate } from '$app/navigation';
	import { Button } from '#lib/components/ui/button/index.js';
	import ArrowLeftIcon from '@lucide/svelte/icons/arrow-left';

	let { href, children } = $props();
	let fromList = $state(false);
	afterNavigate(({ from }) => (fromList = from?.url.pathname === href));
	function back(e) {
		if (!fromList || e.ctrlKey || e.metaKey || e.shiftKey) return;
		e.preventDefault();
		history.back();
	}
</script>

<div>
	<Button variant="ghost" size="sm" class="-ml-2" {href} onclick={back}><ArrowLeftIcon /> {@render children()}</Button>
</div>
