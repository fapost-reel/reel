<script setup lang="ts">
import { Link } from '@inertiajs/vue3'
import { onBeforeUnmount, onMounted } from 'vue'
import BeingConnected from '../components/BeingConnected.vue'
import ConnectionBar from '../components/ConnectionBar.vue'
import LineMark from '../components/LineMark.vue'
import NoticeBar from '../components/NoticeBar.vue'
import ProjectList from '../components/ProjectList.vue'
import Rail from '../components/Rail.vue'
import SwitchBar from '../components/SwitchBar.vue'
import { reload, useLive } from '../socket'
import type { Notice, Overview, Wait } from '../types'

/** The entry page: every project of this Mac. The look of what it lists is ProjectList alone. */
defineProps<{ projects: Overview[]; waits: Wait[]; notice: Notice | null; now: string }>()

const only = ['projects', 'waits', 'notice', 'now']
// Every message of every project comes here, and an answer reads them all.
const connection = useLive({ project: '', run: () => '', pause: 1000, request: () => ({ only }) })
// Jig changes the queues too, and a disk comes and goes, with no event of it.
const reread = () => void reload(only)
onMounted(() => window.addEventListener('focus', reread))
onBeforeUnmount(() => window.removeEventListener('focus', reread))
</script>

<template>
    <div class="shell" :class="{ stale: connection === 'reconnecting' || connection === 'restarted' }">
        <Rail />
        <main class="main">
            <header class="top"><div class="title"><h1>All projects</h1><LineMark /></div><Link href="/connect" class="btn primary">Connect project</Link></header>
            <ConnectionBar :connection="connection" :now="now" />
            <!-- "This Mac" is one page for all, and stands in the frame of any project. -->
            <NoticeBar v-if="notice" :notice="notice" :machine="'/projects/' + projects[0].id + '/machine'" />
            <SwitchBar />
            <div class="content"><BeingConnected /><ProjectList :projects="projects" :waits="waits" :now="now" /></div>
        </main>
    </div>
</template>
