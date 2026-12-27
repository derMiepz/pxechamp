<script>
	// The guide: /docs is its README.md with the list of the pages, /docs/network is network.md. Next to it
	// /docs?tab=api and /docs?tab=tokens.
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import * as Tabs from '#lib/components/ui/tabs/index.js';
	import ApiReference from '#lib/ApiReference.svelte';
	import Tokens from '#lib/Tokens.svelte';
	import { Button } from '#lib/components/ui/button/index.js';
	import * as Card from '#lib/components/ui/card/index.js';
	import * as Empty from '#lib/components/ui/empty/index.js';
	import BackLink from '#lib/BackLink.svelte';
	import ArrowLeftIcon from '@lucide/svelte/icons/arrow-left';
	import BookOpenIcon from '@lucide/svelte/icons/book-open';

	const tabs = { guide: 'Guide', api: 'API', tokens: 'Tokens' };
	const asked = $derived(page.url.searchParams.get('tab'));
	const tab = $derived(asked in tabs ? asked : 'guide');
	const show = (t) => goto(t === 'guide' ? '/docs' : `/docs?tab=${t}`);

	const pages = import.meta.glob('../../../../../guide/*.md', { eager: true, import: 'default' });
	const doc = $derived(pages[`../../../../../guide/${page.params.page ?? 'README'}.md`]);

	// after a reload the browser looks for the heading before the page is there
	onMount(() => document.getElementById(decodeURIComponent(location.hash.slice(1)))?.scrollIntoView());
</script>

<svelte:head><title>{tab !== 'guide' ? `${tabs[tab]} · ` : doc ? `${doc.title} · ` : ''}PXEChamp</title></svelte:head>

<Tabs.Root bind:value={() => tab, show}>
	<Tabs.List class="phone:h-11!" aria-label="Docs">
		{#each Object.entries(tabs) as [value, label] (value)}<Tabs.Trigger {value} class="px-3">{label}</Tabs.Trigger>{/each}
	</Tabs.List>
</Tabs.Root>

{#if tab === 'api'}
	<ApiReference />
{:else if tab === 'tokens'}
	<Tokens />
{:else if doc}
	{#if page.params.page}<BackLink href="/docs">Docs</BackLink>{/if}
	<Card.Root>
		<Card.Content>
			<!-- eslint-disable-next-line svelte/no-at-html-tags -- our own files, see guide.js -->
			<article>{@html doc.html}</article>
		</Card.Content>
	</Card.Root>
{:else}
	<Empty.Root>
		<Empty.Header>
			<Empty.Media variant="icon"><BookOpenIcon /></Empty.Media>
			<Empty.Title>No such page in the guide</Empty.Title>
		</Empty.Header>
		<Empty.Content><Button variant="outline" href="/docs"><ArrowLeftIcon /> Docs</Button></Empty.Content>
	</Empty.Root>
{/if}

<style>
	@reference '../../layout.css';

	article {
		@apply text-sm/relaxed break-words;
	}
	article :global {
		h1 {
			@apply mb-4 text-xl font-semibold;
		}
		h2 {
			@apply mt-8 mb-3 scroll-mt-4 border-t pt-6 text-lg font-semibold;
		}
		h3 {
			@apply mt-6 mb-2 scroll-mt-4 text-base font-semibold;
		}
		p, ul, ol, pre, div {
			@apply my-3;
		}
		ul {
			@apply list-disc pl-5;
		}
		ol {
			@apply list-decimal pl-5;
		}
		li {
			@apply my-1.5;
		}
		a {
			@apply text-link underline underline-offset-4;
		}
		/* the lists of pages: more room for a thumb, nothing moves */
		li > a:first-child {
			@apply py-2;
		}
		code {
			@apply bg-muted rounded px-1 py-0.5 font-mono text-xs;
		}
		pre {
			@apply bg-muted overflow-x-auto rounded-md p-3;
		}
		pre code {
			@apply p-0;
		}
		div {
			@apply overflow-x-auto;
		}
		th, td {
			@apply min-w-16 border-b py-2 pr-4 text-left align-top;
		}
	}
</style>
