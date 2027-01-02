<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, useId } from 'vue'
import { ask, tell } from '../actions'
import { useForge } from '../forge'
import { causeChoices } from '../history'
import type { Preview } from '../types'
import CancelAsk from './CancelAsk.vue'
import Dropdown from './Dropdown.vue'
import TeamDiff from './TeamDiff.vue'

/** What would go out, word for word and line by line, the person's yes to exactly that, and what they change of it first. */
// node and stop name the stop that shows it, which an edit of the text names too.
const props = defineProps<{ address: string; busy: boolean; node?: string; stop?: number }>()
const emit = defineEmits<{ send: [digest: string, merge: boolean]; cancel: [data: Record<string, unknown>]; leave: [documents: string[]]; back: [kind: string, words: string, cause: string] }>()

const shown = ref<Preview>()
const failed = ref('')
const loading = ref(false)
/** Whether it is a release, which is never sent back; not known before the answer. */
const release = ref<boolean>()
const forge = useForge()

// Reel asks git and the forge for it, which takes seconds, so it is a request of its own.
async function load() {
    if (loading.value) return
    loading.value = true
    failed.value = ''
    shown.value = undefined
    try {
        const got = await ask<Preview>(props.address + '/preview')
        release.value = !!got.release
        if (got.error) failed.value = got.error
        else {
            shown.value = got
            leaving.value = got.changes.filter((c) => c.leavable && c.unrelated).map((c) => c.path)
        }
    } catch {
        failed.value = 'What would be sent could not be read. Check that Reel runs, then try again.'
    }
    loading.value = false
}
onMounted(load)

/** The documents to leave out. Those that were not changed for this work are chosen to begin with. */
const leaving = ref<string[]>([])
const knowledge = (path: string) => path.startsWith('.ai/knowledge/')
const groups = computed(() =>
    [
        { name: 'Files', changes: shown.value?.changes.filter((c) => !knowledge(c.path)) ?? [] },
        { name: 'Knowledge', changes: shown.value?.changes.filter((c) => knowledge(c.path)) ?? [] },
    ].filter((g) => g.changes.length),
)
/** The files whose lines were asked for: a long change is not drawn before. */
const opened = ref(new Set<string>())

/** What is sent back, why, and the person's words, while they write them. */
const back = ref<{ kind: 'change' | 'knowledge'; words: string; cause: string }>()
const wanted = ref<HTMLTextAreaElement>()
async function writeBack() {
    back.value = { kind: 'change', words: '', cause: '' }
    await nextTick()
    wanted.value?.focus()
}
const kinds = [
    { value: 'change' as const, name: 'Change the code' },
    { value: 'knowledge' as const, name: 'Write the knowledge again' },
]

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
                <dd v-else-if="shown.resolving && shown.to === 'branch'">Nothing is sent: a resolution goes only into the {{ forge.request }} that is open.</dd>
                <dd v-else-if="shown.resolving">The commit goes into the {{ forge.request }} that is open already.</dd>
                <dd v-else>None will be opened. The branch is sent to {{ forge.service }}.</dd>
            </template>
            <template v-for="group in groups" :key="group.name">
                <dt>{{ group.name }}</dt>
                <dd>
                    <ul class="sent-files">
                        <li v-for="c in group.changes" :key="c.path">
                            <details @toggle="($event.target as HTMLDetailsElement).open && opened.add(c.path)">
                                <summary>
                                    <code>{{ c.path }}</code>
                                    <span v-if="c.added || c.removed" class="c2"><span class="sr">Lines added: </span>+{{ c.added }} <span class="sr">Lines removed: </span>−{{ c.removed }}</span>
                                    <span v-if="c.unrelated" class="tag">Not for this change</span>
                                </summary>
                                <p v-if="c.unshown" class="c2">{{ c.unshown }}</p>
                                <TeamDiff v-else-if="opened.has(c.path)" :patch="c.lines" />
                            </details>
                            <p v-if="c.unrelated" class="c2">Only its list of files was changed, and not for the files of this change.</p>
                            <label v-if="c.leavable" class="cn-tick"><input v-model="leaving" type="checkbox" :value="c.path" :disabled="busy" />Leave it out<span class="sr">: {{ c.path }}</span></label>
                        </li>
                    </ul>
                    <div v-if="group.changes.some((c) => c.leavable)" class="actions">
                        <button type="button" class="btn" :disabled="busy || saving || !!editing || !!back || !leaving.length" @click="emit('leave', leaving)">
                            {{ leaving.length > 1 ? 'Leave out ' + leaving.length + ' documents' : 'Leave out the document' }}
                        </button>
                        <span class="c2">{{ leaving.length ? 'Until you press this, they are sent too. ' : '' }}You are shown what is left before anything is sent.</span>
                    </div>
                </dd>
            </template>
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
            <button type="button" class="btn" :disabled="busy || saving || !!back" @click="edit">Edit the text</button>
            <button v-if="shown.reworded" type="button" class="btn ghost" :disabled="busy || saving" @click="save({ own: true })">Use Reel's text</button>
        </div>
    </div>
    <p v-if="shown?.merges" class="c2">Reel merges it once its checks pass. If the commit changes, or the version is raised, you are asked again.</p>
    <p v-if="shown?.resolves" class="c2">If the {{ forge.request }} conflicts with the default branch, Reel has an agent resolve it and sends the result into the same {{ forge.request }}, at most twice in a row. It asks you before the merge of it.</p>
    <div v-if="back" class="send-back">
        <Dropdown v-model="back.kind" :options="kinds" label="What is done again" :disabled="busy" />
        <Dropdown v-model="back.cause" :options="causeChoices()" label="Why it is sent back" placeholder="Why is it sent back?" :disabled="busy" />
        <textarea ref="wanted" v-model="back.words" class="field" rows="4" maxlength="4000" aria-label="What is to be changed" placeholder="What is to be changed" :disabled="busy"></textarea>
        <p class="c2">{{ back.kind === 'change' ? 'The agent changes the code by your words. The checks, the review and the knowledge follow again, then you are asked here.' : 'The agent writes the knowledge again by your words. The code stays as it is, then you are asked here.' }}</p>
    </div>
    <div v-if="back" class="actions stay">
        <button type="button" class="btn primary" :disabled="busy || !back.cause || !back.words.trim()" @click="emit('back', back.kind, back.words.trim(), back.cause)">{{ back.kind === 'change' ? 'Send back the code' : 'Send back the knowledge' }}</button>
        <button type="button" class="btn ghost" :disabled="busy" @click="back = undefined">Keep it</button>
    </div>
    <div v-else class="actions stay">
        <button type="button" class="btn primary" :disabled="busy || !shown || saving || !!editing" @click="emit('send', shown!.digest, !!shown!.merges)">{{ shown?.merges ? 'Send and merge' : 'Send' }}</button>
        <button v-if="failed" type="button" class="btn" :disabled="busy" @click="load">Try again</button>
        <button v-if="release === false" type="button" class="btn" :disabled="busy || saving || !!editing" @click="writeBack">Send back</button>
        <CancelAsk :busy="busy" @cancel="emit('cancel', $event)" />
    </div>
</template>
