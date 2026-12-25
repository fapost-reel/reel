<script setup lang="ts">
import { Link, router } from '@inertiajs/vue3'
import { computed, ref } from 'vue'
import { useForge } from '../forge'
import { minutes, time } from '../format'
import { levels } from '../levels'
import type { State } from '../live'
import type { Frame } from '../types'
import Command from './Command.vue'
import Icon from './Icon.vue'

/** The header with the autopilot's switch and the project's level, and under it what a person has to know first. */
const props = defineProps<{ frame: Frame; connection: State; list: boolean; machine?: boolean }>()
defineEmits<{ list: [] }>()

const positions = [
    { to: 'off', label: 'Off' },
    { to: 'stops', label: 'With stops' },
    { to: 'free', label: 'Without stops' },
] as const

const position = computed(() => positions.find((p) => p.to === props.frame.autopilot.position)?.label)

// Kept here: the next live refresh brings the page's errors anew, without this one.
const refusal = ref('')
const busy = ref(false)

// The level is set in Settings; here it is only said, beside the switch it goes with.
const forge = useForge()
const reaches = computed(() => {
    const name = levels(forge.value).find((l) => l.level === props.frame.autopilot.reach)?.name
    return props.frame.autopilot.reach === 'ask' ? name : 'up to ' + name
})

function post(path: string, data: Record<string, string> = {}) {
    refusal.value = ''
    busy.value = true
    router.post('/projects/' + props.frame.project.id + path, data, {
        preserveScroll: true,
        preserveState: true,
        onError: (errors) => (refusal.value = 'The autopilot stayed ' + position.value + ': ' + (errors.autopilot ?? '')),
        onHttpException: () => {
            refusal.value = 'The request failed; nothing was changed. Reload the page.'
            return false
        },
        onNetworkError: () => {
            refusal.value = 'Reel does not answer; nothing is known to have changed.'
            return false
        },
        onFinish: () => (busy.value = false),
    })
}
</script>

<template>
    <header class="top">
        <button type="button" class="btn list-button" aria-controls="side-list" :aria-expanded="list" @click="$emit('list')">
            <Icon name="chevron" />Runs
        </button>
        <div class="title"><slot /></div>
        <div class="autopilot">
            <span id="autopilot-label" class="c3">Autopilot</span>
            <div class="seg" role="group" aria-labelledby="autopilot-label">
                <button
                    v-for="p in positions"
                    :key="p.to"
                    type="button"
                    :aria-pressed="frame.autopilot.position === p.to"
                    :disabled="busy"
                    @click="post('/autopilot', { to: p.to })"
                >
                    {{ p.label }}
                </button>
            </div>
            <Link class="reaches" :href="'/projects/' + frame.project.id + '/settings'" title="How far Reel takes the work">{{ reaches }}</Link>
        </div>
    </header>

    <!-- Amber is kept for what has an answer to give; a lost connection is neutral. -->
    <div role="status">
        <p v-if="connection === 'reconnecting'" class="banner quiet">
            <Icon name="pause" /><span class="banner-text">Reconnecting. This is how things stood at {{ time(frame.now) }}.</span>
        </p>
        <p v-else-if="connection === 'connecting'" class="banner quiet">Connecting</p>
        <div v-else-if="connection === 'restarted'" class="banner fails">
            <Icon name="failed" class="tone-fail" />
            <span class="banner-text">Reel was restarted, so this page is signed out. Run <code>reel serve</code> to sign in again.</span>
            <Command text="reel serve" />
        </div>
    </div>
    <div v-if="frame.notice" class="banner" :class="frame.notice.state === 'failed' ? 'fails' : 'unsure'">
        <Icon :name="frame.notice.state === 'failed' ? 'failed' : 'unknown'" :class="frame.notice.state === 'failed' ? 'tone-fail' : 'tone-unknown'" />
        <span class="banner-text">
            <b>{{ frame.notice.state === 'failed' ? 'A Telegram message did not go out.' : 'It is not known whether a Telegram message went out.' }}</b>
            {{ frame.notice.where }}, {{ minutes(Date.parse(frame.notice.at)) }}: {{ frame.notice.reason.replace(/\.$/, '') }}.
            {{ frame.notice.state === 'failed' ? 'The run is not affected.' : 'Reel does not send it twice.' }}
            <template v-if="machine && frame.notice.state === 'failed'">Look at the run on this page.</template>
        </span>
        <Link v-if="!machine" class="btn" :href="'/projects/' + frame.project.id + '/machine'">This Mac</Link>
    </div>
    <div v-if="frame.autopilot.suspended" class="banner fails">
        <Icon name="failed" class="tone-fail" />
        <span class="banner-text"><b>Autopilot is suspended.</b> {{ frame.autopilot.suspended }}</span>
        <button type="button" class="btn primary" :disabled="busy" @click="post('/autopilot/resume')">Lift</button>
    </div>
    <p v-if="refusal" class="banner fails" role="alert">
        <Icon name="failed" class="tone-fail" /><span class="banner-text">{{ refusal }}</span>
    </p>
</template>
