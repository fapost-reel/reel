<script setup lang="ts">
import { Link } from '@inertiajs/vue3'
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { ask, tell } from '../actions'
import { connectAt, type Row, type Sent } from '../connect'
import { day } from '../format'
import Icon, { type IconName } from './Icon.vue'
import { trustState } from '../trust'
import '../../css/queue.css'
import '../../css/projects.css'
import '../../css/connect.css'

/** The folders that are being connected and are no projects yet. Reading them starts git. */
const rows = ref<Row[]>([])
const failed = ref('')
const forgetting = ref('')

let asked = 0
async function load() {
    const mine = ++asked
    try {
        const got = await ask<{ error: string; rows: Row[] }>('/connect/rows')
        if (mine !== asked) return
        rows.value = got.rows
        failed.value = got.error
    } catch {
        if (mine === asked) failed.value = 'Reel does not answer, so the folders being connected could not be read.'
    }
}

const gone = new AbortController()
async function forget(path: string) {
    if (forgetting.value) return
    forgetting.value = path
    try {
        const got = await tell<Sent>('/connect/forget', gone.signal, { path })
        if (got.error) failed.value = got.error
        else await load()
    } catch {
        failed.value = 'Reel does not answer; nothing is known to have changed.'
    } finally {
        forgetting.value = ''
    }
}

onMounted(() => {
    void load()
    window.addEventListener('focus', load)
})
onBeforeUnmount(() => {
    window.removeEventListener('focus', load)
    gone.abort()
    asked++
})

const proposed: [string, IconName, string] = ['Documents wait for you', 'waiting', 'tone-wait']
const words: Record<string, [string, IconName, string]> = {
    waits: ['Waits for the merge', 'waiting', 'tone-wait'],
    behind: ['Waits for the merge, the branch is behind', 'waiting', 'tone-wait'],
    old: ['Branch of an earlier connection', 'unknown', ''],
    foreign: ['reel/attach is another branch', 'failed', 'tone-fail'],
    none: ['No branch yet', 'pending', ''],
    pull: ['Merged on the server, not pulled', 'waiting', 'tone-wait'],
    connected: ['Merged, ready to add', 'completed', ''],
    refused: ['Cannot be read', 'failed', 'tone-fail'],
}
const said = (row: Row) => (row.state === 'none' && row.reading ? proposed : (words[row.state] ?? words.refused!))
const made = (row: Row) => (row.state === 'waits' || row.state === 'behind') && Date.parse(row.since) > 0
</script>

<template>
    <section v-if="rows.length || failed" class="cn-rows" aria-labelledby="being-connected">
        <h2 id="being-connected" class="queue-head">Being connected <span class="c3">{{ rows.length }}</span></h2>
        <p v-if="failed" class="cn-failed tone-fail" role="alert">{{ failed }} <button type="button" class="btn small" @click="load">Try again</button></p>
        <ul class="projects">
            <li v-for="row in rows" :key="row.path" class="project">
                <div class="project-head">
                    <div>
                        <h2>{{ row.name }}</h2>
                        <p class="c3">{{ row.path }}</p>
                    </div>
                    <div class="project-acts">
                        <Link class="btn" :href="connectAt(row.path)" :aria-label="'Open ' + row.name">Open</Link>
                        <button type="button" class="btn ghost" :disabled="!!forgetting" :aria-label="'Forget ' + row.name" @click="forget(row.path)">{{ forgetting === row.path ? 'Forgetting' : 'Forget it' }}</button>
                    </div>
                </div>
                <div>
                    <span v-if="row.trust === '' || row.trust === 'no'" class="status"><Icon name="unknown" />{{ trustState(row.trust) }}</span>
                    <span v-else class="status" :class="said(row)[2]"><Icon :name="said(row)[1]" />{{ said(row)[0] }}</span>
                    <p v-if="row.why" class="c2">{{ row.why }}</p>
                    <p v-else-if="made(row)" class="c2">Branch <code>reel/attach</code>, made {{ day(row.since) }}</p>
                </div>
            </li>
        </ul>
    </section>
</template>
