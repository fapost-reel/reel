<script setup lang="ts">
import { Link } from '@inertiajs/vue3'
import { minutes } from '../format'
import type { Notice } from '../types'
import Icon from './Icon.vue'

/** Stands over every page while the newest Telegram message did not certainly go out. */
// machine is the address of "This Mac", "" on that page itself.
defineProps<{ notice: Notice; machine: string }>()
</script>

<template>
    <div class="banner" :class="notice.state === 'failed' ? 'fails' : 'unsure'">
        <Icon :name="notice.state === 'failed' ? 'failed' : 'unknown'" :class="notice.state === 'failed' ? 'tone-fail' : 'tone-unknown'" />
        <span class="banner-text">
            <b>{{ notice.state === 'failed' ? 'A Telegram message did not go out.' : 'It is not known whether a Telegram message went out.' }}</b>
            {{ notice.where }}, {{ minutes(Date.parse(notice.at)) }}: {{ notice.reason.replace(/\.$/, '') }}.
            {{ notice.state === 'failed' ? 'The work is not affected.' : 'Reel does not send it twice.' }}
        </span>
        <Link v-if="machine" class="btn" :href="machine">This Mac</Link>
    </div>
</template>
