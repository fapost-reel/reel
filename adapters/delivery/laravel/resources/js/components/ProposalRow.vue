<script setup lang="ts">
import { ref } from 'vue'
import { moment } from '../format'
import { action } from '../proposal'
import type { Proposal } from '../types'
import CancelAsk from './CancelAsk.vue'
import SpecDraft from './SpecDraft.vue'

/** An agent's proposal with a button of its own. A cancel asks in its place first. */
defineProps<{ proposal: Proposal; busy: boolean; address: string }>()
const emit = defineEmits<{ take: []; dismiss: [] }>()
/** A draft that moved is not sent. */
const held = ref(false)
</script>

<!-- The reason is the agent's words: interpolated only, never markup. -->
<template>
    <div :id="'proposal-' + proposal.id" class="proposal">
        <p class="c2">Proposed by an agent ({{ proposal.client }}), {{ moment(proposal.madeAt) }}.</p>
        <p>{{ proposal.reason }}</p>
        <SpecDraft v-if="proposal.kind === 'spec_edit' && proposal.spec" :proposal="proposal" :address="address" @held="held = $event" />
        <div class="actions">
            <!-- The person's cancel names the proposal's number, so no reason is asked for. -->
            <CancelAsk v-if="proposal.kind === 'cancel_run'" :busy="busy" :label="action(proposal)" danger no-reason @cancel="emit('take')" />
            <button v-else type="button" class="btn" :disabled="busy || held" @click="emit('take')">{{ action(proposal) }}</button>
            <button type="button" class="btn ghost" :disabled="busy" @click="emit('dismiss')">Dismiss</button>
        </div>
    </div>
</template>
