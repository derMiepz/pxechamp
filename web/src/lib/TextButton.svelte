<script>
	// A word of a sentence that does something, it looks as a link. The margin takes the room for a finger back, so the line stays where it is
	let { onclick, children } = $props();
</script>

<button type="button" class="phone:-my-2 phone:py-2 cursor-pointer underline underline-offset-4" {onclick}>{@render children()}</button>
