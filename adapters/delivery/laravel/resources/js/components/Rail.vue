<script setup lang="ts">
import { Link } from '@inertiajs/vue3'
import { ref } from 'vue'
import FaultReport from './FaultReport.vue'
import Icon from './Icon.vue'
import ThemeSwitch from './ThemeSwitch.vue'
import Window from './Window.vue'

// counts is what waits for the person in a section, by its name.
withDefaults(defineProps<{ href?: string; counts?: Partial<Record<string, number>>; section?: 'runs' | 'conversations' | 'queue' | 'flow' | 'reviews' | 'release' | 'specs' | 'knowledge' | 'settings' | 'machine' }>(), { section: 'runs' })

const entries = [
    { section: 'runs', path: '', name: 'Runs' },
    { section: 'conversations', path: '/conversations', name: 'Conversations' },
    { section: 'queue', path: '/queue', name: 'Queue' },
    { section: 'flow', path: '/flow', name: 'Flow' },
    { section: 'reviews', path: '/reviews', name: 'Reviews' },
    { section: 'release', path: '/release', name: 'Release' },
    { section: 'specs', path: '/specs', name: 'Specs' },
    { section: 'knowledge', path: '/knowledge', name: 'Knowledge' },
    { section: 'settings', path: '/settings', name: 'Settings' },
    { section: 'machine', path: '/machine', name: 'This Mac' },
] as const
/** A fault in Reel itself can be told from every page. */
const reporting = ref(false)
/** The words beside a count, for those who do not see its colour. */
const say = (name: string, count?: number) => (count ? `${name}: ${count} ${count === 1 ? 'waits' : 'wait'} for you` : name)
</script>

<template>
    <nav class="rail" aria-label="Sections">
        <Link class="rail-item" :class="{ on: !href }" href="/" aria-label="All projects" :aria-current="href ? undefined : 'page'"><Icon name="logo" /><span class="rail-name" aria-hidden="true">All projects</span></Link>
        <template v-if="href">
            <Link
                v-for="e in entries"
                :key="e.section"
                class="rail-item"
                :class="{ on: e.section === section }"
                :href="href + e.path"
                :aria-label="say(e.name, counts?.[e.section])"
                :aria-current="e.section === section ? 'page' : undefined"
            >
                <Icon :name="e.section === 'conversations' ? 'talk' : e.section" />
                <span class="rail-name" aria-hidden="true">{{ e.name }}</span>
                <span v-if="counts?.[e.section]" class="rail-count" aria-hidden="true">{{ counts?.[e.section] }}</span>
            </Link>
        </template>
        <button type="button" class="rail-item rail-last" aria-label="Report a fault" @click="reporting = true"><Icon name="fault" /><span class="rail-name" aria-hidden="true">Report a fault</span></button>
        <ThemeSwitch />
        <Window v-if="reporting" title="Report a fault in Reel" @close="reporting = false">
            <FaultReport alone />
        </Window>
    </nav>
</template>
