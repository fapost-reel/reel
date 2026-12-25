<script setup lang="ts">
import { Link } from '@inertiajs/vue3'
import Icon from './Icon.vue'

withDefaults(defineProps<{ href?: string; section?: 'runs' | 'queue' | 'specs' | 'knowledge' | 'settings' | 'machine' }>(), { section: 'runs' })

const entries = [
    { section: 'runs', path: '', name: 'Runs' },
    { section: 'queue', path: '/queue', name: 'Queue' },
    { section: 'specs', path: '/specs', name: 'Specs' },
    { section: 'knowledge', path: '/knowledge', name: 'Knowledge' },
    { section: 'settings', path: '/settings', name: 'Settings' },
    { section: 'machine', path: '/machine', name: 'This Mac' },
] as const
</script>

<template>
    <nav class="rail" aria-label="Sections">
        <span class="logo"><Icon name="logo" /><span class="sr">Reel</span></span>
        <template v-if="href">
            <Link
                v-for="e in entries"
                :key="e.section"
                class="rail-item"
                :class="{ on: e.section === section }"
                :href="href + e.path"
                :aria-label="e.name"
                :aria-current="e.section === section ? 'page' : undefined"
                :title="e.name"
            >
                <Icon :name="e.section" />
            </Link>
        </template>
    </nav>
</template>
