<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { ask, useAction } from '../actions'
import { useForge } from '../forge'
import { limit, moment, type ProjectScripts } from '../scripts'

/**
 * The project's scripts that run after a merge: their list and every text of .reel/hooks/, and the
 * person's yes to exactly these.
 */
const props = defineProps<{ address: string }>()

const scripts = ref<ProjectScripts | null>(null)
const unread = ref('')
/** A yes stands, maybe to a text the branch does not hold any more. */
const standing = ref(false)
const open = ref(new Set<string>())
async function read() {
    try {
        const got = await ask<{ scripts: ProjectScripts | null; standing: boolean; error: string }>(props.address + '/settings/scripts')
        unread.value = got.error
        standing.value = got.standing
        scripts.value = got.scripts
        // What waits for a yes stands open, the first at least.
        const first = got.scripts?.scripts[0]?.path
        if (first && !got.scripts!.allowed) open.value = new Set([first])
    } catch {
        unread.value = 'The scripts could not be read. Reload the page to try again.'
    }
}
onMounted(read)

const { busy, refusal, post } = useAction()
const forge = useForge()
// The yes names the text that was shown: another one by now is refused, and shown.
const allow = () => post(props.address + '/settings/scripts/allow', { digest: scripts.value!.digest }, { onFinish: read })
const off = () => post(props.address + '/settings/scripts/off', {}, { onFinish: read })

function toggle(path: string) {
    if (!open.value.delete(path)) open.value.add(path)
}

/** The listed scripts in their order, then the other files of the folder. */
const rows = computed(() => {
    const s = scripts.value
    if (!s) return []
    const text = new Map(s.files.map((f) => [f.path, f.text]))
    const listed = s.scripts.map((h) => ({
        path: h.path,
        when: 'after a merge' + (h.ask ? ', asks you first' : ''),
        limit: 'up to ' + limit(h.timeoutMs),
        text: text.get(h.path) ?? '',
    }))
    const others = s.files
        .filter((f) => !s.scripts.some((h) => h.path === f.path))
        .map((f) => ({ path: f.path, when: 'a file beside them', limit: '', text: f.text }))
    return [...listed, ...others]
})
const none = computed(() => scripts.value && !scripts.value.found && !scripts.value.problem)
</script>

<template>
    <section class="scripts" aria-labelledby="project-scripts">
        <h2 id="project-scripts">Project scripts</h2>
        <p v-if="unread" class="tone-fail" role="alert">{{ unread }}</p>
        <p v-else-if="!scripts" class="c2" role="status">Reading the scripts</p>
        <p v-else-if="none" class="c2">None. To run a script after a merge, commit <code>.reel/hooks.yaml</code> and the script in <code>.reel/hooks/</code>.</p>
        <p v-else-if="scripts.problem" class="tone-fail" role="alert">{{ scripts.problem }}</p>
        <template v-else>
            <p v-if="scripts.allowed" class="c2">Allowed on {{ moment(scripts.allowedAt) }}. Merges since then run them.</p>
            <p v-else class="c2">After Reel merges a run's {{ forge.request }}, it runs these scripts of <code>.reel/hooks.yaml</code> on this Mac.</p>
            <ul class="script-list">
                <li v-for="row in rows" :key="row.path">
                    <div class="script-row">
                        <code>{{ row.path }}</code>
                        <span class="c2">{{ row.when }}</span>
                        <span class="c2">{{ row.limit }}</span>
                        <span>
                            <button type="button" class="btn" :aria-expanded="open.has(row.path)" @click="toggle(row.path)">
                                {{ open.has(row.path) ? 'Hide the text' : 'Show the text' }}
                            </button>
                        </span>
                    </div>
                    <pre v-if="open.has(row.path)" class="script-text"><code>{{ row.text }}</code></pre>
                </li>
            </ul>
            <template v-if="!scripts.allowed">
                <p class="script-warning">
                    They run with your rights: the network, your files, the Keychain, <code>{{ forge.tool }}</code> and ssh. A script that starts code of the project gives
                    your rights to that code too, also when the autopilot merged it. Other programs see its arguments and environment, so keep tokens out of
                    both. If a file in <code>.reel/hooks/</code> or the list changes, Reel asks again.
                </p>
                <button type="button" class="btn primary" :disabled="busy" @click="allow">Allow these scripts</button>
            </template>
        </template>
        <p v-if="refusal" class="tone-fail" role="alert">{{ refusal }}</p>
        <template v-if="standing">
            <p v-if="!scripts?.allowed" class="c2 script-warning">An earlier text is still allowed: it runs again if the default branch returns to it.</p>
            <button type="button" class="btn" :disabled="busy" @click="off">Turn off</button>
        </template>
    </section>
</template>
