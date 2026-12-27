import { getContext, setContext } from 'svelte';

// shared between the parts: the input group the popup is anchored to, and the open state
const key = Symbol('combobox');
export const setComboboxContext = (ctx) => setContext(key, ctx);
export const getComboboxContext = () => getContext(key);
