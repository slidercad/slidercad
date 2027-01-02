<script lang="ts">
	import { scrollOffset } from '../lib/scrollOffset';
	import Pane from './Pane.svelte';
	import VariablesManager from './VariablesManager.svelte';
</script>

<Pane pane="variables" id="variables-pane">
	<div class="nav-pane__scroll flex-1 overflow-x-hidden" {@attach scrollOffset}>
		<VariablesManager mode="pane" />
	</div>
</Pane>
