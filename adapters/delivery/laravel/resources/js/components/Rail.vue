<script setup lang="ts">
import { Link } from '@inertiajs/vue3'
import Icon from './Icon.vue'
import ThemeSwitch from './ThemeSwitch.vue'

// counts is what waits for the person in a section, by its name.
withDefaults(defineProps<{ href?: string; counts?: { runs: number; conversations: number }; section?: 'runs' | 'conversations' | 'queue' | 'release' | 'specs' | 'knowledge' | 'settings' | 'machine' }>(), { section: 'runs' })

const entries = [
    { section: 'runs', path: '', name: 'Runs' },
    { section: 'conversations', path: '/conversations', name: 'Conversations' },
    { section: 'queue', path: '/queue', name: 'Queue' },
    { section: 'release', path: '/release', name: 'Release' },
    { section: 'specs', path: '/specs', name: 'Specs' },
    { section: 'knowledge', path: '/knowledge', name: 'Knowledge' },
    { section: 'settings', path: '/settings', name: 'Settings' },
    { section: 'machine', path: '/machine', name: 'This Mac' },
] as const
/** The words beside a count, for those who do not see its colour. */
const say = (name: string, count?: number) => (count ? `${name}: ${count} ${count === 1 ? 'waits' : 'wait'} for you` : name)
const countOf = (counts: { runs: number; conversations: number } | undefined, section: string) =>
    section === 'runs' || section === 'conversations' ? counts?.[section] : undefined
</script>

<template>
    <nav class="rail" aria-label="Sections">
        <Link class="rail-item" :class="{ on: !href }" href="/" aria-label="All projects" title="All projects" :aria-current="href ? undefined : 'page'"><Icon name="logo" /></Link>
        <template v-if="href">
            <Link
                v-for="e in entries"
                :key="e.section"
                class="rail-item"
                :class="{ on: e.section === section }"
                :href="href + e.path"
                :aria-label="say(e.name, countOf(counts, e.section))"
                :aria-current="e.section === section ? 'page' : undefined"
                :title="say(e.name, countOf(counts, e.section))"
            >
                <Icon :name="e.section === 'conversations' ? 'talk' : e.section" />
                <span v-if="countOf(counts, e.section)" class="rail-count" aria-hidden="true">{{ countOf(counts, e.section) }}</span>
            </Link>
        </template>
        <ThemeSwitch class="rail-theme" />
    </nav>
</template>
