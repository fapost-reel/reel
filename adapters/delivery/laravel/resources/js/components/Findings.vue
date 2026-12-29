<script setup lang="ts">
import { finding } from '../status'
import type { Finding } from '../types'
import Status from './Status.vue'

/** What review found. waits says that the run waits for the person because of what blocks. */
defineProps<{ findings: Finding[]; waits: boolean }>()
</script>

<template>
    <section class="findings" aria-labelledby="findings-title">
        <h2 id="findings-title">Findings</h2>
        <div role="table" aria-labelledby="findings-title">
            <div class="findings-row head" role="row">
                <span role="columnheader">Number</span>
                <span role="columnheader">Severity</span>
                <span role="columnheader">Status</span>
                <span role="columnheader">Place</span>
                <span role="columnheader">Summary</span>
            </div>
            <div v-for="f in findings" :key="f.id" class="findings-row finding" role="row">
                <span class="finding-id" role="cell">{{ f.id }}</span>
                <span role="cell"><span class="tag">{{ f.severity }}</span></span>
                <span role="cell"><Status :said="finding(f.status, waits && f.blocks)" /></span>
                <span role="cell"><code v-if="f.where !== '-'">{{ f.where }}</code><span v-else class="c3">no file</span></span>
                <span class="finding-words" role="cell">
                    <span>{{ f.summary }}<span v-if="f.round > 0" class="c3 finding-round">found in review {{ f.round }}</span></span>
                    <span v-if="f.reason" class="c2">{{ f.reason }}</span>
                </span>
            </div>
        </div>
    </section>
</template>
