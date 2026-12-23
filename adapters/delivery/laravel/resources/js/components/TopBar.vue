<script setup lang="ts">
import { router } from '@inertiajs/vue3'
import { computed, ref } from 'vue'
import { time } from '../format'
import { levels } from '../levels'
import type { State } from '../live'
import type { Frame, Level } from '../types'
import Command from './Command.vue'
import Icon from './Icon.vue'

/** The header with the autopilot's switch, and under it the project's level and what a person has to know first. */
const props = defineProps<{ frame: Frame; connection: State; list: boolean }>()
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

// What the level means for the two kinds of run: the autopilot's, and one a person starts.
const means = computed(() => {
    switch (props.frame.autopilot.reach) {
        case 'commit':
            return 'Nothing leaves this machine.'
        case 'ask':
            return 'Every run shows what it would send and waits for your yes.'
        case 'merge':
            return 'The autopilot goes there by itself. A run you start asks before it sends and before it merges.'
        default:
            return 'The autopilot goes there by itself. A run you start asks before it sends.'
    }
})

const levelName = computed(() => levels.find((l) => l.level === props.frame.autopilot.reach)?.name)

// The select shows what was picked before anything is saved, so a refusal puts the old level back.
function setLevel(select: HTMLSelectElement) {
    post('/reach', { level: select.value as Level }, () => {
        select.value = props.frame.autopilot.reach
        return 'The level stayed ' + levelName.value
    })
}

function post(path: string, data: Record<string, string> = {}, stayed = () => 'The autopilot stayed ' + position.value) {
    refusal.value = ''
    busy.value = true
    router.post('/projects/' + props.frame.project.id + path, data, {
        preserveScroll: true,
        preserveState: true,
        onError: (errors) => (refusal.value = stayed() + ': ' + (errors.autopilot ?? '')),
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
        </div>
    </header>

    <div class="banner quiet level">
        <label for="autopilot-level">Reel takes the work as far as</label>
        <select id="autopilot-level" :value="frame.autopilot.reach" :disabled="busy" @change="setLevel($event.target as HTMLSelectElement)">
            <option v-for="l in levels" :key="l.level" :value="l.level">{{ l.name }}</option>
        </select>
        <span>{{ means }}</span>
    </div>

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
    <div v-if="frame.autopilot.suspended" class="banner fails">
        <Icon name="failed" class="tone-fail" />
        <span class="banner-text"><b>Autopilot is suspended.</b> {{ frame.autopilot.suspended }}</span>
        <button type="button" class="btn primary" :disabled="busy" @click="post('/autopilot/resume')">Lift</button>
    </div>
    <p v-if="refusal" class="banner fails" role="alert">
        <Icon name="failed" class="tone-fail" /><span class="banner-text">{{ refusal }}</span>
    </p>
</template>
