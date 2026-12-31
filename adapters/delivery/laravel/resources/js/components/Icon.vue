<script setup lang="ts">
/** The icons of the design. Each takes the colour of the text around it. */
export type IconName =
    | 'logo' | 'specs' | 'knowledge' | 'queue' | 'flow' | 'up' | 'down' | 'grip' | 'more' | 'link' | 'runs' | 'reviews' | 'release' | 'settings' | 'machine' | 'chevron' | 'talk' | 'pause' | 'paused'
    | 'pending' | 'ready' | 'running' | 'waiting' | 'completed' | 'failed' | 'unknown' | 'cancelled' | 'superseded'
    | 'not_verified' | 'passed' | 'check_failed'
    | 'not_accepted' | 'accepted' | 'rejected' | 'copy' | 'check' | 'unplug' | 'theme' | 'sun' | 'moon' | 'fault'

defineProps<{ name: IconName }>()

const shield = 'M7 1.2l4.8 1.7v3.6c0 3-2 5.1-4.8 6.3-2.8-1.2-4.8-3.3-4.8-6.3V2.9z'
const flag = 'M3 13V1.6h8.2L9.4 4.7l1.8 3.1H3'
</script>

<template>
    <svg v-if="name === 'logo'" class="icon icon-logo" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.6" aria-hidden="true">
        <path d="M10 18a8 8 0 118-8v8z" />
        <circle cx="10" cy="10" r="2.4" fill="currentColor" stroke="none" />
    </svg>
    <svg v-else class="icon" viewBox="0 0 14 14" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
        <path v-if="name === 'runs'" d="M4 2.6l7 4.4-7 4.4z" />
        <path v-else-if="name === 'release'" d="M2 2.2h4.8L12 7.4 7.4 12 2 6.8zM4.8 5v.1" />
        <template v-else-if="name === 'reviews'">
            <path d="M1.4 7C2.8 4.4 4.7 3.1 7 3.1S11.2 4.4 12.6 7C11.2 9.6 9.3 10.9 7 10.9S2.8 9.6 1.4 7z" />
            <circle cx="7" cy="7" r="1.7" />
        </template>
        <path v-else-if="name === 'talk'" d="M2 2.6h10v6.8H6.6L3.6 12V9.4H2z" />
        <path v-else-if="name === 'specs'" d="M3 2.2v9.6M3 3h7.5L9 5l1.5 2H3M6 10.6h5.5" />
        <path v-else-if="name === 'knowledge'" d="M7 3.6C5.6 2.6 3.9 2.3 2 2.4v8.3c1.9-.1 3.6.2 5 1.2 1.4-1 3.1-1.3 5-1.2V2.4c-1.9-.1-3.6.2-5 1.2zM7 3.6v8.3" />
        <path v-else-if="name === 'queue'" d="M2 3.2h.1M2 7h.1M2 10.8h.1M5 3.2h7M5 7h7M5 10.8h7" />
        <path v-else-if="name === 'flow'" d="M2 2.4h4v3H2zM8 8.6h4v3H8zM4 5.4v4.7h4" />
        <path v-else-if="name === 'up'" d="M7 11.4V2.8M3.4 6.2L7 2.6l3.6 3.6" />
        <path v-else-if="name === 'down'" d="M7 2.6v8.6M3.4 7.8L7 11.4l3.6-3.6" />
        <path v-else-if="name === 'link'" d="M3.4 2.2v5.2a2.4 2.4 0 002.4 2.4h5M8.4 7.2l2.6 2.6-2.6 2.6" />
        <path v-else-if="name === 'grip'" d="M5 3v.1M9 3v.1M5 7v.1M9 7v.1M5 11v.1M9 11v.1" stroke-width="2" />
        <path v-else-if="name === 'more'" d="M2.6 7v.1M7 7v.1M11.4 7v.1" stroke-width="2.2" />
        <path v-else-if="name === 'settings'" d="M2 4h5.5M11 4h1M2 10h1.5M7 10h5M9.2 2.4v3.2M5.2 8.4v3.2" />
        <path v-else-if="name === 'machine'" d="M2 2.8h10v6.6H2zM5 12h4M7 9.4V12" />
        <path v-else-if="name === 'chevron'" d="M4 5.5L7 8.5l3-3" />
        <path v-else-if="name === 'pause'" d="M5 3v8M9 3v8" />
        <path v-else-if="name === 'copy'" d="M5 5h7v7H5zM9 5V2H2v7h3" />
        <path v-else-if="name === 'check'" d="M2.6 7.4l3 3 5.8-6.6" />
        <path v-else-if="name === 'unplug'" d="M12.6 1.4l-1.5 1.5M1.4 12.6l1.5-1.5M7.2 3.8l3 3 1-1a2.1 2.1 0 00-3-3zM6.8 10.2l-3-3-1 1a2.1 2.1 0 003 3zM5 8.4l1.5-1.5M5.6 9l1.5-1.5" />
        <path v-else-if="name === 'fault'" d="M4.4 6.4a2.6 2.6 0 015.2 0v2.4a2.6 2.6 0 01-5.2 0zM7 6.4v5M5.2 4.2L3.8 2.4M8.8 4.2l1.4-1.8M4.4 7.4H1.8M9.6 7.4h2.6M4.8 9.8l-2.2 1.6M9.2 9.8l2.2 1.6" stroke-width="1.3" />
        <path v-else-if="name === 'moon'" d="M11.8 8.4A5 5 0 115.6 2.2a4 4 0 006.2 6.2z" />
        <template v-else-if="name === 'sun'">
            <circle cx="7" cy="7" r="2.4" />
            <path d="M7 1.4v1M7 11.6v1M1.4 7h1M11.6 7h1M3 3l.7.7M10.3 10.3l.7.7M11 3l-.7.7M3.7 10.3L3 11" />
        </template>
        <template v-else-if="name === 'theme'">
            <circle cx="7" cy="7" r="5.2" />
            <path d="M7 1.8a5.2 5.2 0 010 10.4z" fill="currentColor" stroke="none" />
        </template>
        <template v-else-if="name === 'paused'">
            <circle cx="7" cy="7" r="5.2" />
            <path d="M5.6 5v4M8.4 5v4" />
        </template>
        <circle v-else-if="name === 'pending'" cx="7" cy="7" r="5.2" stroke-dasharray="2 2.1" />
        <template v-else-if="name === 'ready'">
            <circle cx="7" cy="7" r="5.2" />
            <path d="M5.8 4.8L9 7 5.8 9.2z" fill="currentColor" stroke="none" />
        </template>
        <template v-else-if="name === 'running'">
            <circle cx="7" cy="7" r="5.2" opacity=".3" />
            <path d="M7 1.8a5.2 5.2 0 015.2 5.2" />
            <circle cx="7" cy="7" r="2" fill="currentColor" stroke="none" />
        </template>
        <template v-else-if="name === 'waiting'">
            <circle cx="7" cy="7" r="6" fill="currentColor" stroke="none" />
            <path class="icon-cut" d="M5.5 4.8v4.4M8.5 4.8v4.4" />
        </template>
        <template v-else-if="name === 'completed'">
            <circle cx="7" cy="7" r="5.2" />
            <path d="M4.7 7.2l1.6 1.6 3-3.4" />
        </template>
        <template v-else-if="name === 'failed'">
            <circle cx="7" cy="7" r="6" fill="currentColor" stroke="none" />
            <path class="icon-cut" d="M5 5l4 4M9 5L5 9" />
        </template>
        <template v-else-if="name === 'unknown'">
            <path d="M7 1.4l6 10.8H1z" />
            <path d="M7 5.4v3M7 10.3v.1" />
        </template>
        <template v-else-if="name === 'cancelled'">
            <circle cx="7" cy="7" r="5.2" />
            <path d="M3.6 10.4l6.8-6.8" />
        </template>
        <template v-else-if="name === 'superseded'">
            <circle cx="7" cy="7" r="5.2" opacity=".5" />
            <path d="M4.6 7h4.6M7.4 5.1L9.3 7 7.4 8.9" />
        </template>
        <path v-else-if="name === 'not_verified'" :d="shield" stroke-dasharray="2 2" />
        <template v-else-if="name === 'passed'">
            <path :d="shield" fill="currentColor" />
            <path class="icon-cut" d="M4.8 6.8l1.6 1.6 2.9-3.2" />
        </template>
        <template v-else-if="name === 'check_failed'">
            <path :d="shield" fill="currentColor" />
            <path class="icon-cut" d="M5.3 5l3.4 3.4M8.7 5L5.3 8.4" />
        </template>
        <path v-else-if="name === 'not_accepted'" :d="flag" />
        <path v-else-if="name === 'accepted'" :d="flag" fill="currentColor" />
        <template v-else>
            <path :d="flag" />
            <path d="M5.4 3.6l3 2.4M8.4 3.6l-3 2.4" />
        </template>
    </svg>
</template>
