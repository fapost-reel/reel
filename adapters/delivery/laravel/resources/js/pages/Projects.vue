<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import AddProject from '../components/AddProject.vue'
import ConnectionBar from '../components/ConnectionBar.vue'
import Icon from '../components/Icon.vue'
import LineMark from '../components/LineMark.vue'
import NoticeBar from '../components/NoticeBar.vue'
import ProjectList from '../components/ProjectList.vue'
import Rail from '../components/Rail.vue'
import SwitchBar from '../components/SwitchBar.vue'
import ThemeSwitch from '../components/ThemeSwitch.vue'
import Window from '../components/Window.vue'
import { reload, useLive } from '../socket'
import type { Notice, Overview } from '../types'

/** The entry page: every project of this Mac. The look of what it lists is ProjectList alone. */
defineProps<{ projects: Overview[]; notice: Notice | null; now: string }>()

const adding = ref(false)
const only = ['projects', 'notice', 'now']
// Every message of every project comes here, and an answer reads them all.
const connection = useLive({ project: '', run: () => '', pause: 1000, request: () => ({ only }) })
// Jig changes the queues too, and a disk comes and goes, with no event of it.
const reread = () => void reload(only)
onMounted(() => window.addEventListener('focus', reread))
onBeforeUnmount(() => window.removeEventListener('focus', reread))
</script>

<template>
    <div class="shell all-projects" :class="{ stale: connection === 'reconnecting' || connection === 'restarted' }">
        <Rail />
        <main class="main">
            <header class="top">
                <div class="title"><span class="top-logo"><Icon name="logo" /></span><h1>All projects</h1><LineMark /></div>
                <button type="button" class="btn" @click="adding = true">Add project</button>
                <ThemeSwitch class="top-theme" />
            </header>
            <Window v-if="adding" title="Add project" @close="adding = false"><AddProject @added="adding = false" /></Window>
            <ConnectionBar :connection="connection" :now="now" />
            <!-- "This Mac" is one page for all, and stands in the frame of any project. -->
            <NoticeBar v-if="notice" :notice="notice" :machine="'/projects/' + projects[0].id + '/machine'" />
            <SwitchBar />
            <div class="content"><ProjectList :projects="projects" /></div>
        </main>
    </div>
</template>
