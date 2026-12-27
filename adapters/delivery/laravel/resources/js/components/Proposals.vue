<script setup lang="ts">
import { useAction } from '../actions'
import type { Proposal } from '../types'
import Icon from './Icon.vue'
import ProposalRow from './ProposalRow.vue'

/** What agents laid ready for the person's press, on the page of what it is about. */
const props = defineProps<{ project: string; proposals: Proposal[] }>()

const { busy, refusal, post } = useAction()
const press = (p: Proposal, what: 'take' | 'decline') => post('/projects/' + props.project + '/proposals/' + p.id + '/' + what, {})
</script>

<!-- What an agent wrote is interpolated only, never markup. -->
<template>
    <section v-if="proposals.length || refusal" class="proposals" aria-label="Agents ask for your yes">
        <h2 v-if="proposals.length"><Icon name="waiting" class="tone-wait" />{{ proposals.length === 1 ? 'An agent asks for your yes' : 'Agents ask for your yes' }}</h2>
        <p v-if="refusal" class="tone-fail" role="alert">{{ refusal }}</p>
        <ProposalRow v-for="p in proposals" :key="p.id" :proposal="p" :address="'/projects/' + project" :busy="busy" @take="press(p, 'take')" @dismiss="press(p, 'decline')" />
    </section>
</template>
