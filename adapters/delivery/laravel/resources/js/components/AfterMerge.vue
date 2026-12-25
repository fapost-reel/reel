<script setup lang="ts">
import { Link } from '@inertiajs/vue3'
import { computed, ref } from 'vue'
import { useAction } from '../actions'
import { line, type MergeScript, type MergeScripts } from '../scripts'
import Status from './Status.vue'

/** The project's scripts of a run: what became of each, and what a person may do. */
const props = defineProps<{ scripts: MergeScripts; address: string; settings: string; clock: number }>()

const { busy, refusal, post } = useAction()
const open = ref(new Set<string>())
function toggle(row: string) {
    if (!open.value.delete(row)) open.value.add(row)
}
// One script may stand under both moments.
const key = (s: MergeScript) => s.moment + ' ' + s.path
const onlyMerge = computed(() => [...props.scripts.problems, ...props.scripts.list].every((s) => s.moment !== 'opened'))
const title = computed(() => (onlyMerge.value ? 'After the merge' : 'Project scripts'))
// What a row of the other moment says of when it ran; the one about its age says so itself.
const detail = (s: MergeScript) => [s.moment === 'opened' && s.held !== 'old' ? 'when it was opened' : '', line(s, props.clock).detail].filter(Boolean).join(', ')

const words = { leave: 'Leave it', run: 'Run', again: 'Run again', stop: 'Stop' }
// The press names the state that was shown, so that a second one, or an old page, does nothing.
function press(action: keyof typeof words, s: Pick<MergeScript, 'path' | 'seq'>) {
    const path = action === 'run' || action === 'again' ? 'run' : action
    post(props.address + '/scripts/' + path, { script: s.path, seq: s.seq })
}
// The output of a failed start is what the person came for.
const shows = (s: MergeScript) => !!s.output && (s.state === 'failed' || open.value.has(key(s)))
</script>

<template>
    <section class="after-merge" :aria-label="title">
        <h2>{{ title }}</h2>
        <p v-if="refusal" class="tone-fail" role="alert">{{ refusal }}</p>
        <ul>
            <li v-for="p in scripts.problems" :key="p.moment" class="after-row">
                <code>.reel/hooks.yaml</code>
                <Status v-if="p.left" :said="{ icon: 'cancelled', label: 'Left', tone: 'quiet' }" />
                <Status v-else :said="{ icon: 'waiting', label: 'Not started', tone: 'wait' }" />
                <span class="c2">{{ p.moment === 'opened' ? 'when it was opened, ' + p.text : p.text }}</span>
                <span v-if="!p.left" class="after-actions">
                    <Link :href="settings">Look at them</Link>
                    <button type="button" class="btn" :disabled="busy" @click="press('leave', { path: '', seq: p.seq })">Leave it</button>
                </span>
            </li>
            <li v-for="s in scripts.list" :key="key(s)">
                <div class="after-row">
                    <code>{{ s.path }}</code>
                    <Status :said="line(s, clock).said" />
                    <span class="c2">{{ detail(s) }}</span>
                    <span class="after-actions">
                        <Link v-if="line(s, clock).look" :href="settings">Look at them</Link>
                        <button v-for="a in line(s, clock).actions" :key="a" type="button" class="btn" :disabled="busy" @click="press(a, s)">{{ words[a] }}</button>
                        <button v-if="s.output && s.state !== 'failed'" type="button" class="btn" :aria-expanded="open.has(key(s))" @click="toggle(key(s))">
                            {{ open.has(key(s)) ? 'Hide the output' : 'Show the output' }}
                        </button>
                    </span>
                </div>
                <pre v-if="shows(s)" class="script-text"><code>{{ s.output }}</code></pre>
            </li>
        </ul>
    </section>
</template>
