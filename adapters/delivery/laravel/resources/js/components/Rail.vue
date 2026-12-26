<script setup lang="ts">
import { Link } from '@inertiajs/vue3'
import Icon from './Icon.vue'

withDefaults(defineProps<{ href?: string; waiting?: number; section?: 'runs' | 'waiting' | 'conversations' | 'queue' | 'release' | 'specs' | 'knowledge' | 'settings' | 'machine' }>(), { section: 'runs' })

const entries = [
    { section: 'runs', path: '', name: 'Runs' },
    { section: 'waiting', path: '/waiting', name: 'Waiting for you' },
    { section: 'conversations', path: '/conversations', name: 'Conversations' },
    { section: 'queue', path: '/queue', name: 'Queue' },
    { section: 'release', path: '/release', name: 'Release' },
    { section: 'specs', path: '/specs', name: 'Specs' },
    { section: 'knowledge', path: '/knowledge', name: 'Knowledge' },
    { section: 'settings', path: '/settings', name: 'Settings' },
    { section: 'machine', path: '/machine', name: 'This Mac' },
] as const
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
                :aria-label="e.section === 'waiting' && waiting ? e.name + ': ' + waiting : e.name"
                :aria-current="e.section === section ? 'page' : undefined"
                :title="e.name"
            >
                <Icon :name="e.section === 'waiting' ? 'inbox' : e.section === 'conversations' ? 'talk' : e.section" />
                <span v-if="e.section === 'waiting' && waiting" class="rail-count" aria-hidden="true">{{ waiting }}</span>
            </Link>
        </template>
    </nav>
</template>
