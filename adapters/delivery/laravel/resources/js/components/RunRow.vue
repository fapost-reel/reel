<script setup lang="ts">
import { Link } from '@inertiajs/vue3'
import { age } from '../format'
import { mark } from '../scripts'
import { cardAsks, messageAsks, runExecution } from '../status'
import type { RunEntry } from '../types'
import Status from './Status.vue'

const props = defineProps<{ project: string; run: RunEntry; current?: 'page' | 'true'; now: string }>()

// The strip is a picture of the stages; its words say the same.
const strip = () => props.run.strip.map((s, i) => 'stage ' + (i + 1) + ' ' + (s || 'not started')).join(', ')
</script>

<template>
    <li>
        <Link class="run-item" :href="'/projects/' + project + '/runs/' + run.id" :aria-current="current">
            <Status :said="runExecution(run.asksMerge || run.pullLeft?.waits ? 'waiting' : run.status, run.need)" wordless />
            <b class="run-task">{{ run.task }}</b>
            <span class="c3">{{ age(run.createdAt, Date.parse(now)) }}</span>
            <span class="run-steps">
                <!-- Empty until the first step has judged the class. -->
                <span v-if="run.class" class="run-class" title="Class of the task">{{ run.class }}</span>
                <span class="strip" role="img" :aria-label="strip()">
                    <i v-for="(state, i) in run.strip" :key="i" :class="state" />
                </span>
            </span>
            <Status v-if="run.proposed" class="run-script" :said="{ icon: 'waiting', label: 'An agent asks for your yes', tone: 'wait' }" />
            <Status v-if="mark(run.script)" class="run-script" :said="mark(run.script)!" />
            <Status v-if="run.cardAsks" class="run-script" :said="cardAsks" />
            <Status v-if="run.messageAsks" class="run-script" :said="messageAsks" />
        </Link>
    </li>
</template>
