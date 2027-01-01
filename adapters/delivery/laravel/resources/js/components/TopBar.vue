<script setup lang="ts">
import { trustBar, whyUntrusted } from '../trust'
import { Link, router } from '@inertiajs/vue3'
import { computed, ref } from 'vue'
import { useForge } from '../forge'
import { tries } from '../format'
import { levels } from '../levels'
import type { State } from '../live'
import type { Frame } from '../types'
import ConnectionBar from './ConnectionBar.vue'
import Icon from './Icon.vue'
import LineMark from './LineMark.vue'
import NoticeBar from './NoticeBar.vue'

/** The header with the autopilot's switch and the project's level, and under it what a person has to know first. */
const props = defineProps<{ frame: Frame; connection: State; list: boolean; bare?: boolean; machine?: boolean }>()
defineEmits<{ list: [] }>()

const positions = [
    { to: 'off', label: 'Off' },
    { to: 'stops', label: 'With stops' },
    { to: 'free', label: 'Without stops' },
] as const

const position = computed(() => positions.find((p) => p.to === props.frame.autopilot.position)?.label)

const waiting = computed(() =>
    props.frame.autopilot.waits === 'network' ? 'The network or the provider cannot be reached.' : "The provider's limit is reached.")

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
        <button v-if="!bare" type="button" class="btn list-button" aria-controls="side-list" :aria-expanded="list" @click="$emit('list')">
            <Icon name="chevron" />Runs
        </button>
        <div class="title"><slot /><LineMark /></div>
        <div class="autopilot">
            <span id="autopilot-label" class="c3">Autopilot</span>
            <div class="seg" role="group" aria-labelledby="autopilot-label">
                <button
                    v-for="p in positions"
                    :key="p.to"
                    type="button"
                    :aria-pressed="frame.autopilot.position === p.to"
                    :disabled="busy || (p.to !== 'off' && !!whyUntrusted(frame.project.trust))"
                    :aria-describedby="p.to !== 'off' && whyUntrusted(frame.project.trust) ? trustBar : undefined"
                    :title="p.to === 'off' ? undefined : whyUntrusted(frame.project.trust) || undefined"
                    @click="post('/autopilot', { to: p.to })"
                >
                    {{ p.label }}
                </button>
            </div>
            <Link class="reaches" :href="'/projects/' + frame.project.id + '/settings'" title="How far Reel takes the work">{{ reaches }}</Link>
        </div>
    </header>

    <ConnectionBar :connection="connection" :now="frame.now" />
    <NoticeBar v-if="frame.notice" :notice="frame.notice" :machine="machine ? '' : '/projects/' + frame.project.id + '/machine'" />
    <div v-if="frame.autopilot.suspended" class="banner fails">
        <Icon name="failed" class="tone-fail" />
        <span class="banner-text"><b>Autopilot is suspended.</b> {{ frame.autopilot.suspended }}<template v-if="frame.autopilot.again"> Reel tries again by itself {{ tries(frame.autopilot.again, frame.now) }}.</template></span>
        <button type="button" class="btn primary" :disabled="busy" @click="post('/autopilot/resume')">Lift</button>
    </div>
    <div v-else-if="frame.autopilot.waits && frame.autopilot.again" class="banner">
        <Icon name="pending" />
        <span class="banner-text"><b>Autopilot waits.</b> {{ waiting }} Reel tries again by itself {{ tries(frame.autopilot.again, frame.now) }}.</span>
        <button type="button" class="btn" :disabled="busy" @click="post('/autopilot/resume')">Try now</button>
    </div>
    <p v-if="refusal" class="banner fails" role="alert">
        <Icon name="failed" class="tone-fail" /><span class="banner-text">{{ refusal }}</span>
    </p>
</template>
