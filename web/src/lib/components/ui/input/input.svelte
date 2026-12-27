<script>
	import { cn } from "#lib/utils.js";
	import EyeIcon from '@lucide/svelte/icons/eye';
	import EyeOffIcon from '@lucide/svelte/icons/eye-off';
	let {
		ref = $bindable(null),
		value = $bindable(),
		type,
		files = $bindable(),
		revealable = false, // with type="password": eye button to show the value
		// with type="password": false = a text input masked by CSS instead, so the browser
		// doesn't offer to save it as the site's password (for API keys and secrets)
		savable = true,
		class: className,
		"data-slot": dataSlot = "input",
		...restProps
	} = $props();

	let shown = $state(false);
	// browsers without -webkit-text-security keep the real password input, the value must
	// never show in plain text
	const canMask = typeof CSS !== 'undefined' && CSS.supports('-webkit-text-security', 'disc');
	const masked = $derived(!savable && type === 'password' && canMask);
	// the dots come from our own font, so they look the same in every browser (the input's
	// font stays the fallback for the placeholder, which isn't masked)
	const maskStyle = "-webkit-text-security: disc; font-family: 'Mask Dots', var(--font-mono)";
</script>

{#if type === "file"}
	<input
		bind:this={ref}
		data-slot={dataSlot}
		class={cn(
			"dark:bg-input/30 border-input focus-visible:border-ring focus-visible:ring-ring/50 aria-invalid:ring-destructive/20 dark:aria-invalid:ring-destructive/40 aria-invalid:border-destructive dark:aria-invalid:border-destructive/50 disabled:bg-input/50 dark:disabled:bg-input/80 h-8 rounded-lg border bg-transparent px-2.5 py-1 text-base transition-colors file:h-6 file:text-sm file:font-medium focus-visible:ring-3 aria-invalid:ring-3 md:text-sm w-full min-w-0 outline-none file:inline-flex file:border-0 file:bg-transparent file:text-foreground placeholder:text-muted-foreground disabled:cursor-not-allowed disabled:opacity-50",
			className
		)}
		type="file"
		bind:files
		bind:value
		{...restProps}
	/>
{:else if revealable}
	<div class="relative">
		<input
			bind:this={ref}
			data-slot={dataSlot}
			class={cn(
				"dark:bg-input/30 border-input focus-visible:border-ring focus-visible:ring-ring/50 aria-invalid:ring-destructive/20 dark:aria-invalid:ring-destructive/40 aria-invalid:border-destructive dark:aria-invalid:border-destructive/50 disabled:bg-input/50 dark:disabled:bg-input/80 h-8 rounded-lg border bg-transparent px-2.5 py-1 text-base transition-colors file:h-6 file:text-sm file:font-medium focus-visible:ring-3 aria-invalid:ring-3 md:text-sm w-full min-w-0 outline-none file:inline-flex file:border-0 file:bg-transparent file:text-foreground placeholder:text-muted-foreground disabled:cursor-not-allowed disabled:opacity-50",
				'pr-8',
				className
			)}
			type={shown || masked ? 'text' : type}
			style={masked && !shown ? maskStyle : undefined}
			bind:value
			{...restProps}
		/>
		<!-- plain button: no transitions/active offset, mousedown keeps focus in the input -->
		<button
			type="button"
			class="text-muted-foreground hover:text-foreground focus-visible:text-foreground absolute inset-y-0 right-0 flex w-8 items-center justify-center outline-none [&_svg]:size-4"
			aria-label={shown ? 'Hide' : 'Show'}
			title={shown ? 'Hide' : 'Show'}
			onmousedown={(e) => e.preventDefault()}
			onclick={() => (shown = !shown)}
		>
			{#if shown}<EyeOffIcon />{:else}<EyeIcon />{/if}
		</button>
	</div>
{:else}
	<input
		bind:this={ref}
		data-slot={dataSlot}
		class={cn(
			"dark:bg-input/30 border-input focus-visible:border-ring focus-visible:ring-ring/50 aria-invalid:ring-destructive/20 dark:aria-invalid:ring-destructive/40 aria-invalid:border-destructive dark:aria-invalid:border-destructive/50 disabled:bg-input/50 dark:disabled:bg-input/80 h-8 rounded-lg border bg-transparent px-2.5 py-1 text-base transition-colors file:h-6 file:text-sm file:font-medium focus-visible:ring-3 aria-invalid:ring-3 md:text-sm w-full min-w-0 outline-none file:inline-flex file:border-0 file:bg-transparent file:text-foreground placeholder:text-muted-foreground disabled:cursor-not-allowed disabled:opacity-50",
			className
		)}
		{type}
		bind:value
		{...restProps}
	/>
{/if}
