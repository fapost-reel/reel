<script setup lang="ts">
import AppLayout from '../components/AppLayout.vue'
import DecisionList from '../components/Decisions.vue'
import { frameProps, useLive } from '../socket'
import type { Decision, Frame } from '../types'

const props = defineProps<Frame & { decisions: Decision[] }>()

const connection = useLive({
    project: props.project.id,
    run: () => '',
    request: () => ({ only: [...frameProps, 'decisions'] }),
})
</script>

<template>
    <AppLayout :frame="$props" :connection="connection">
        <template #title><h1>Decided without you</h1></template>
        <DecisionList :project="project" :decisions="decisions" />
    </AppLayout>
</template>
