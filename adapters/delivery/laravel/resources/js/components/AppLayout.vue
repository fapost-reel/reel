<script setup lang="ts">
import { ref } from 'vue'
import type { State } from '../live'
import type { Frame } from '../types'
import Rail from './Rail.vue'
import SideList from './SideList.vue'
import TopBar from './TopBar.vue'

/** The shell of a project's pages: the rail, the list and the page under its header. */
defineProps<{ frame: Frame; connection: State; run?: string; section?: 'runs' | 'settings' | 'machine' }>()

// On a narrow screen the list stands behind a button.
const list = ref(false)
</script>

<template>
    <div class="shell" :class="{ stale: connection === 'reconnecting' || connection === 'restarted' }">
        <Rail :href="'/projects/' + frame.project.id" :section="section" />
        <SideList id="side-list" :frame="frame" :current="run" :class="{ open: list }" />
        <main class="main">
            <TopBar :key="frame.project.id" :frame="frame" :connection="connection" :list="list" @list="list = !list">
                <slot name="title" />
            </TopBar>
            <div class="content">
                <slot />
            </div>
            <slot name="dock" />
        </main>
    </div>
</template>
