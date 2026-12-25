<script lang="ts">
	import { agentSession } from '../lib/agentSession.svelte';
	import { loadedSkillCopy, startedBeforeSkill } from '../lib/agentSkills';
	import { errorMessage } from '../lib/errors';
	import { studio } from '../lib/studioState.svelte';
	import Alert from './Alert.svelte';
	import ToolbarButton from './ToolbarButton.svelte';

	/** Long enough to read, and then the terminal has the room again. */
	const CONFIRMATION_MS = 6000;

	/**
	 * Says in the AI Agent pane that the agent works from an old version of the SliderCAD skill: the one
	 * installed is out of date, or the session has not noticed that it was updated. An update from here is confirmed for a moment.
	 */

	let agent = $derived(agentSession.current);
	let session = $derived(agentSession.session);
	let copy = $derived(agent && loadedSkillCopy(agent.id, studio.skillsStatus?.targets ?? []));

	let outdated = $derived(copy?.status === 'update_available');
	let needsNewSession = $derived(
		Boolean(session?.running && agent && !agent.reloads_skills && startedBeforeSkill(session.started_at, copy)),
	);

	let updating = $state(false);
	let error = $state('');
	let confirmation = $state('');
	/** What the user closed: the notice for one version of the skill, or for one session. */
	let dismissed = $state<string[]>([]);
	let subject = $derived(outdated ? `skill ${studio.skillsStatus?.embedded_hash}` : `session ${session?.id}`);
	let shown = $derived(Boolean(agent) && (outdated || needsNewSession) && !dismissed.includes(subject));

	$effect(() => {
		if (!confirmation) return;
		const timer = setTimeout(() => (confirmation = ''), CONFIRMATION_MS);
		return () => clearTimeout(timer);
	});

	async function update() {
		updating = true;
		error = '';
		try {
			await studio.updateSkills();
			// Where it takes a new session, the notice of that says that the skill was updated.
			if (!needsNewSession) {
				confirmation = session?.running
					? `SliderCAD skill updated. ${agent?.label} uses it from your next message.`
					: 'SliderCAD skill updated.';
			}
		} catch (err) {
			error = errorMessage(err);
		} finally {
			updating = false;
		}
	}
</script>

{#if error}
	<div class="nav-pane__notice">
		<Alert variant="error" onDismiss={() => (error = '')}>Could not update the skill: {error}</Alert>
	</div>
{/if}
{#if confirmation}
	<div class="nav-pane__notice">
		<Alert variant="success" onDismiss={() => (confirmation = '')}>{confirmation}</Alert>
	</div>
{/if}
{#if shown && agent}
	<div class="nav-pane__notice">
		<Alert variant="info" onDismiss={() => dismissed.push(subject)}>
			{#snippet action()}
				{#if outdated}
					<ToolbarButton
						label={updating ? 'Updating…' : 'Update'}
						tone="primary"
						disabled={updating}
						onclick={() => void update()}
					/>
				{:else}
					<ToolbarButton
						label="New Session"
						tone="primary"
						disabled={agentSession.starting}
						onclick={() => void agentSession.start(agent.id)}
					/>
				{/if}
			{/snippet}
			{#if outdated}
				{agent.label}'s SliderCAD skill is out of date.
			{:else}
				SliderCAD skill updated. Start a new session to use it.
			{/if}
		</Alert>
	</div>
{/if}
