<script lang="ts">
	import { onMount } from 'svelte';
	import { goto } from '$app/navigation';
	import { authState } from '$lib/auth.svelte';

	onMount(() => {
		goto(authState.isLoggedIn ? '/devices' : '/login');
	});
</script>
