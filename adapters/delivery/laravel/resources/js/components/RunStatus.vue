<script setup lang="ts">
import { computed } from 'vue'
import { attempts, duration } from '../format'
import { acceptance, evaluation, outsideStatus, runExecution } from '../status'
import { duration as lasted } from '../timeline'
import type { Step } from '../route'
import type { Run } from '../types'
import Amount from './Amount.vue'
import NoData from './NoData.vue'
import Status from './Status.vue'

/** The line under the header: what the run is, and what it took. */
// step is the one the run is at, for as long as it is at one.
const props = defineProps<{ run: Run; clock: number; step?: Step | null }>()
defineEmits<{ step: [] }>()

// Time that has passed since the answer counts for what still runs or waits.
const since = computed(() => Math.max(0, props.clock - Date.parse(props.run.readAt)))
const work = computed(() => props.run.times.workMs + (props.run.times.running ? since.value : 0))
// A pause is no wait for the person.
const waits = computed(() => props.run.status === 'waiting' && props.run.need !== 'paused')
const waited = computed(() => props.run.times.waitingMs + (waits.value ? since.value : 0))
// What waited outside Reel is neither.
const outside = computed(() => (props.run.outside ?? []).filter((s) => s.span))
const beyond = computed(() => outside.value.reduce((ms, s) => ms + (lasted(s.span!, props.clock) ?? 0), 0))
// Zero is "none" unless something ran long enough to be measured, however short.
const measured = computed(() =>
    props.run.stages.some((s) => s.nodes.some((n) => n.attempts.some((a) => a.span && a.span.outcome !== 'unknown'))),
)
const sum = (metric: string) => props.run.sums.find((s) => s.metric === metric)
</script>

<template>
    <div class="run-status">
        <button v-if="step" type="button" class="step-now" :class="step.kind" :title="'Show ' + step.stage" @click="$emit('step')">
            <Status :said="runExecution(run.status, run.need)" /><b>{{ step.stage }}</b><span class="c2">{{ step.at }} of {{ run.stages.length }}</span>
        </button>
        <Status v-else :said="runExecution(run.status, run.need)" />
        <slot />
        <Status :said="evaluation(run.evaluation)" />
        <Status :said="acceptance(run.acceptance)" />
        <dl class="metrics">
            <div v-if="sum('tokens')">
                <dt>Tokens</dt>
                <dd><Amount :sum="sum('tokens')!" /></dd>
            </div>
            <div>
                <dt>Work</dt>
                <dd>
                    <NoData v-if="run.times.unknown && !work" />
                    <template v-else>{{ measured ? duration(work) : 'none' }}</template>
                    <template v-if="run.times.unknown && work">, {{ attempts(run.times.unknown) }} <NoData /></template>
                </dd>
            </div>
            <div>
                <dt>Waiting</dt>
                <dd :class="{ 'tone-wait': waits }">{{ waited ? duration(waited) : 'none' }}</dd>
            </div>
            <div v-if="outside.length">
                <dt>Outside</dt>
                <dd :class="{ 'tone-wait': outside.some((s) => outsideStatus(s).tone === 'wait') }">{{ duration(beyond) }}</dd>
            </div>
            <div v-if="sum('cost')">
                <dt>Cost</dt>
                <dd><Amount :sum="sum('cost')!" /></dd>
            </div>
        </dl>
        <p v-if="run.reason && run.status !== 'waiting'" class="run-reason c2">{{ run.reason }}</p>
    </div>
</template>
