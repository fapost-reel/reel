<script setup lang="ts">
import { onMounted, ref, watchEffect } from 'vue'
import { ask } from '../actions'
import type { Proposal } from '../types'
import TeamDiff from './TeamDiff.vue'
import '../../css/settings.css'

/** The draft of a specification, word for word, and how it stands against the default branch. */
const props = defineProps<{ proposal: Proposal; address: string }>()
/** held: the draft cannot be sent as it stands. */
const emit = defineEmits<{ held: [boolean] }>()

interface Standing { moved: string[]; already: boolean; blocked: string; stale: string; error: string }

/** null while the daemon is asked. */
const standing = ref<Standing | null>(null)
/** Why it was not compared, "" when it was. */
const unread = ref('')
onMounted(async () => {
    try {
        const got = await ask<Standing>(props.address + '/waiting/proposals/' + props.proposal.id + '/standing')
        unread.value = got.error || got.stale
        standing.value = got
    } catch (e) {
        unread.value = e instanceof Error ? e.message : 'Reel does not answer.'
    }
})
watchEffect(() => emit('held', !unread.value && !!standing.value && (standing.value.already || standing.value.moved.length > 0)))
</script>

<!-- The specification's own words and the forge's: interpolated only, never markup. -->
<template>
    <p class="c2">Edit of the specification <code>{{ proposal.spec!.id }}</code>, drafted on commit <code>{{ proposal.spec!.commit.slice(0, 7) }}</code>.</p>
    <p v-if="unread" class="c2">Not compared: {{ unread.replace(/\.$/, '') }}. Reel compares again when you press.</p>
    <p v-else-if="!standing" class="c2" role="status">Comparing with the default branch…</p>
    <p v-else-if="standing.already" class="tone-wait">This edit is on the default branch already.</p>
    <p v-else-if="standing.moved.length" class="tone-wait">
        Changed on the default branch since the draft: {{ standing.moved.join(', ') }}. Ask the agent to draft it again.
    </p>
    <p v-if="!unread && standing?.blocked" class="c2">{{ standing.blocked }}</p>
    <template v-for="f in proposal.spec!.files" :key="f.path">
        <p><code>{{ f.path }}</code></p>
        <TeamDiff :old="f.before" :new="f.after" />
    </template>
</template>
