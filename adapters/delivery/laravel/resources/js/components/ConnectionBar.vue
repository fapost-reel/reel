<script setup lang="ts">
import { time } from '../format'
import type { State } from '../live'
import Command from './Command.vue'
import Icon from './Icon.vue'

/** Says when the page no longer hears of what is new. now is when it was read. */
defineProps<{ connection: State; now: string }>()
</script>

<template>
    <!-- Amber is kept for what has an answer to give; a lost connection is neutral. -->
    <div role="status">
        <p v-if="connection === 'reconnecting'" class="banner quiet">
            <Icon name="pause" /><span class="banner-text">Reconnecting. This is how things stood at {{ time(now) }}.</span>
        </p>
        <p v-else-if="connection === 'connecting'" class="banner quiet">Connecting</p>
        <div v-else-if="connection === 'restarted'" class="banner fails">
            <Icon name="failed" class="tone-fail" />
            <span class="banner-text">Reel was restarted, so this page is signed out. Run <code>reel serve</code> to sign in again.</span>
            <Command text="reel serve" />
        </div>
    </div>
</template>
