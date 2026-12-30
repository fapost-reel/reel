<script setup lang="ts">
import { onMounted, onUnmounted, ref, useId } from 'vue'
import { ask, tell } from '../actions'
import { useForge } from '../forge'
import type { Preview } from '../types'
import CancelAsk from './CancelAsk.vue'

/** What would go out, word for word, and the person's yes to exactly that. */
// node and stop name the stop that shows it, which an edit of the text names too.
const props = defineProps<{ address: string; busy: boolean; node?: string; stop?: number }>()
const emit = defineEmits<{ send: [digest: string, merge: boolean]; cancel: [data: Record<string, unknown>] }>()

const shown = ref<Preview>()
const failed = ref('')
const loading = ref(false)
const forge = useForge()

// Reel asks git and the forge for it, which takes seconds, so it is a request of its own.
async function load() {
    if (loading.value) return
    loading.value = true
    failed.value = ''
    shown.value = undefined
    try {
        const got = await ask<Preview>(props.address + '/preview')
        if (got.error) failed.value = got.error
        else shown.value = got
    } catch {
        failed.value = 'What would be sent could not be read. Check that Reel runs, then try again.'
    }
    loading.value = false
}
onMounted(load)

/** The title and the text being written, and why they were not taken as written. */
const editing = ref<{ title: string; text: string }>()
const saving = ref(false)
const unsaved = ref('')
const field = useId()
const left = new AbortController()
onUnmounted(() => left.abort())

function edit() {
    unsaved.value = ''
    editing.value = { ...shown.value!.words! }
}

// Saving is no yes: what comes back is shown, and Send is pressed for that.
async function save(words: Record<string, unknown>) {
    saving.value = true
    unsaved.value = ''
    try {
        const got = await tell<Preview>(props.address + '/wording', left.signal, { node: props.node, stop: props.stop, ...words })
        if (got.error) unsaved.value = got.error
        else {
            shown.value = got
            editing.value = undefined
            if (!got.reworded && !words.own) unsaved.value = 'What you wrote did not fit what Reel says now, so Reel shows its own text. Edit it again.'
        }
    } catch {
        unsaved.value = 'The text could not be saved. Check that Reel runs, then try again.'
    }
    saving.value = false
}
</script>

<!-- The title and the body hold the agent's words: interpolated only, never markup. -->
<template>
    <p v-if="loading" class="c2" role="status">Reading what would be sent. This takes a few seconds.</p>
    <p v-if="failed" class="tone-fail" role="alert">{{ failed }}</p>
    <div v-if="shown" class="send-preview">
        <dl class="pairs">
            <template v-if="shown.to !== 'commit'">
                <dt>Repository</dt>
                <dd><code>{{ shown.repository }}</code></dd>
                <dt>Account</dt>
                <dd>{{ shown.account }}</dd>
            </template>
            <dt>Branch</dt>
            <dd><code>{{ shown.branch }}</code></dd>
            <template v-if="shown.title">
                <dt>Into</dt>
                <dd><code>{{ shown.base }}</code></dd>
                <dt>Title</dt>
                <dd class="send-title">{{ shown.title }}</dd>
                <dt>Body</dt>
                <dd><pre class="artifact-text">{{ shown.body }}</pre></dd>
                <template v-if="editing">
                    <dt><label :for="field + 'title'">Your title</label></dt>
                    <dd><input :id="field + 'title'" v-model="editing.title" class="field" maxlength="200" :disabled="saving" /></dd>
                    <dt><label :for="field + 'text'">Your text</label></dt>
                    <dd>
                        <textarea :id="field + 'text'" v-model="editing.text" class="field" rows="16" :disabled="saving"></textarea>
                        <p class="c2">Reel adds its last lines itself, and breaks what the forge would act on.</p>
                    </dd>
                </template>
            </template>
            <template v-else>
                <dt>{{ forge.Request }}</dt>
                <dd v-if="shown.to === 'commit'">Nothing is sent. The branch is added to this repository.</dd>
                <dd v-else>None will be opened. The branch is sent to {{ forge.service }}.</dd>
            </template>
            <dt>Files</dt>
            <dd>
                <ul>
                    <li v-for="file in shown.files" :key="file"><code>{{ file }}</code></li>
                </ul>
            </dd>
            <template v-if="shown.leftOut.length">
                <dt>Not sent</dt>
                <dd>
                    <ul>
                        <li v-for="file in shown.leftOut" :key="file"><code>{{ file }}</code></li>
                    </ul>
                </dd>
            </template>
        </dl>
        <p v-if="unsaved" class="tone-fail" role="alert">{{ unsaved }}</p>
        <div v-if="editing" class="actions">
            <button type="button" class="btn" :disabled="busy || saving" @click="save({ ...editing, over: shown.own })">Save and show</button>
            <button type="button" class="btn ghost" :disabled="saving" @click="editing = undefined; unsaved = ''">Discard the edit</button>
            <span v-if="saving" class="c2" role="status">Saving. This takes a few seconds.</span>
        </div>
        <div v-else-if="shown.title && shown.words" class="actions">
            <button type="button" class="btn" :disabled="busy || saving" @click="edit">Edit the text</button>
            <button v-if="shown.reworded" type="button" class="btn ghost" :disabled="busy || saving" @click="save({ own: true })">Use Reel's text</button>
        </div>
    </div>
    <p v-if="shown?.merges" class="c2">Reel merges it once its checks pass. If the commit changes, or the version is raised, you are asked again.</p>
    <div class="actions stay">
        <button type="button" class="btn primary" :disabled="busy || !shown || saving || !!editing" @click="emit('send', shown!.digest, !!shown!.merges)">{{ shown?.merges ? 'Send and merge' : 'Send' }}</button>
        <button v-if="failed" type="button" class="btn" :disabled="busy" @click="load">Try again</button>
        <CancelAsk :busy="busy" @cancel="emit('cancel', $event)" />
    </div>
</template>
