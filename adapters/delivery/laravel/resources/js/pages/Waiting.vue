<script setup lang="ts">
import AppLayout from '../components/AppLayout.vue'
import WaitingList from '../components/WaitingList.vue'
import { frameProps, useLive } from '../socket'
import type { Frame, WaitingList as List } from '../types'

const props = defineProps<Frame & { list: List }>()

const connection = useLive({
    project: props.project.id,
    run: () => '',
    request: () => ({ only: [...frameProps, 'list'] }),
})
</script>

<template>
    <AppLayout :frame="$props" :connection="connection" section="conversations">
        <template #title><h1>Waiting for you</h1></template>
        <WaitingList :project="project.id" :list="list" />
    </AppLayout>
</template>
