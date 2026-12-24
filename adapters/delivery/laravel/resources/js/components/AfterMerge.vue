<script setup lang="ts">
import { Link } from '@inertiajs/vue3'
import { ref } from 'vue'
import { useAction } from '../actions'
import { line, type MergeScript, type MergeScripts } from '../scripts'
import Status from './Status.vue'

/** The project's scripts of a run's merge: what became of each, and what a person may do. */
const props = defineProps<{ scripts: MergeScripts; address: string; settings: string; clock: number }>()

const { busy, refusal, post } = useAction()
const open = ref(new Set<string>())
function toggle(path: string) {
    if (!open.value.delete(path)) open.value.add(path)
}

const words = { leave: 'Leave it', run: 'Run', again: 'Run again', stop: 'Stop' }
// The press names the state that was shown, so that a second one, or an old page, does nothing.
function press(action: keyof typeof words, s: Pick<MergeScript, 'path' | 'seq'>) {
    const path = action === 'run' || action === 'again' ? 'run' : action
    post(props.address + '/scripts/' + path, { script: s.path, seq: s.seq })
}
// The output of a failed start is what the person came for.
const shows = (s: MergeScript) => !!s.output && (s.state === 'failed' || open.value.has(s.path))
</script>

<template>
    <section class="after" aria-label="After the merge">
        <h2>After the merge</h2>
        <p v-if="refusal" class="tone-fail" role="alert">{{ refusal }}</p>
        <ul>
            <li v-if="scripts.problem" class="after-row">
                <code>.reel/hooks.yaml</code>
                <Status v-if="scripts.problemLeft" :said="{ icon: 'cancelled', label: 'Left', tone: 'quiet' }" />
                <Status v-else :said="{ icon: 'waiting', label: 'Not started', tone: 'wait' }" />
                <span class="c2">{{ scripts.problem }}</span>
                <span v-if="!scripts.problemLeft" class="after-actions">
                    <Link :href="settings">Look at them</Link>
                    <button type="button" class="btn" :disabled="busy" @click="press('leave', { path: '', seq: scripts.problemSeq })">Leave it</button>
                </span>
            </li>
            <li v-for="s in scripts.list" :key="s.path">
                <div class="after-row">
                    <code>{{ s.path }}</code>
                    <Status :said="line(s, clock).said" />
                    <span class="c2">{{ line(s, clock).detail }}</span>
                    <span class="after-actions">
                        <Link v-if="line(s, clock).look" :href="settings">Look at them</Link>
                        <button v-for="a in line(s, clock).actions" :key="a" type="button" class="btn" :disabled="busy" @click="press(a, s)">{{ words[a] }}</button>
                        <button v-if="s.output && s.state !== 'failed'" type="button" class="btn" :aria-expanded="open.has(s.path)" @click="toggle(s.path)">
                            {{ open.has(s.path) ? 'Hide the output' : 'Show the output' }}
                        </button>
                    </span>
                </div>
                <pre v-if="shows(s)" class="script-text"><code>{{ s.output }}</code></pre>
            </li>
        </ul>
    </section>
</template>
