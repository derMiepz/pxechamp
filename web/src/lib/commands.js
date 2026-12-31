// The rows of the command menu (Commands.svelte), as many as there is room for. groups: { heading, items, most }, most: at
// most so many of them. left: how many there are besides
export function cut(groups, room) {
	return groups
		.map(({ heading, items, most = Infinity }) => {
			const fit = items.slice(0, Math.min(most, Math.max(0, room)));
			room -= fit.length;
			return { heading, items: fit, left: Math.max(0, items.length - most) };
		})
		.filter((g) => g.items.length);
}
