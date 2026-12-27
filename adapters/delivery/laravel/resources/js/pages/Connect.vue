<script setup lang="ts">
import { Link } from '@inertiajs/vue3'
import { computed, onBeforeUnmount, onMounted, ref, useId } from 'vue'
import { ask, tell, useAction } from '../actions'
import Command from '../components/Command.vue'
import ConnectMerge from '../components/ConnectMerge.vue'
import ConnectPlan from '../components/ConnectPlan.vue'
import Icon from '../components/Icon.vue'
import LineMark from '../components/LineMark.vue'
import Rail from '../components/Rail.vue'
import { connectAt, useFolderWindow, type Look } from '../connect'
import { forgeWords } from '../forge'
import '../../css/queue.css'
import '../../css/connect.css'

/** Connecting a folder: choose it, see what changes, get the branch merged. */
const props = defineProps<{ path: string }>()

const typed = ref(props.path)
const look = ref<Look | null>(null)
/** Counts the answers, so that the parts below are made anew for each: no yes outlives its plan. */
const shown = ref(0)
const reading = ref(false)
const failed = ref('')
const connecting = ref(false)
const refusal = ref('')
const field = useId()
const { choosing, failed: windowFailed, choose } = useFolderWindow((chosen) => void (typed.value = chosen))
const add = useAction()

let asked = 0
const gone = new AbortController()
onBeforeUnmount(() => {
    asked++
    gone.abort()
})

function show(got: Look) {
    look.value = got
    shown.value++
}

async function read(path: string) {
    if (!path.trim()) return
    const mine = ++asked
    reading.value = true
    failed.value = ''
    refusal.value = ''
    add.refusal.value = ''
    try {
        const got = await ask<Look>('/connect/look?path=' + encodeURIComponent(path))
        if (mine !== asked) return
        show(got)
        typed.value = got.path
        // A reload looks at the same folder.
        window.history.replaceState(window.history.state, '', connectAt(got.path))
    } catch {
        if (mine !== asked) return
        look.value = null
        failed.value = 'Reel does not answer, so the folder could not be read. Look again.'
    } finally {
        if (mine === asked) reading.value = false
    }
}
onMounted(() => void read(props.path))

async function connect(yes: string[]) {
    const plan = look.value?.plan
    if (!plan || connecting.value) return
    connecting.value = true
    refusal.value = ''
    try {
        const got = await tell<Look>('/connect', gone.signal, { path: look.value!.path, base: plan.base, digest: plan.digest, yes })
        // An answer with no state is a press that did nothing: the plan stays.
        if (got.state) show(got)
        else refusal.value = got.error
    } catch {
        if (!gone.signal.aborted) refusal.value = 'Reel does not answer, so it is not known whether the commit was made. Reload the page.'
    } finally {
        connecting.value = false
    }
}

const addIt = () => add.post('/projects', { path: look.value!.path })

const form = computed(() => !reading.value && (!look.value || look.value.state === 'refused'))
const step = computed(() => {
    const state = reading.value ? undefined : look.value?.state
    if (!state || state === 'refused') return 0
    return state === 'plan' || state === 'bare' || state === 'connected' || state === 'pull' ? 1 : 2
})
const steps = ['Folder', 'What changes', 'Merge']
</script>

<template>
    <div class="shell">
        <Rail />
        <main class="main">
            <header class="top"><div class="title"><h1>Connect project</h1><LineMark /></div><Link href="/" class="btn ghost">Leave</Link></header>
            <nav class="cn-steps" aria-label="Steps">
                <span v-for="(name, at) in steps" :key="name" :aria-current="at === step ? 'step' : undefined">{{ at + 1 }} {{ name }}</span>
            </nav>
            <p v-if="reading" class="cn-lead c2" role="status">Reading the folder</p>
            <div v-else-if="form" class="content">
                <p v-if="look" class="banner fails" role="alert">
                    <Icon name="failed" class="tone-fail" />
                    <span class="banner-text"><b>{{ look.path }} cannot be connected yet.</b> Nothing was changed.</span>
                </p>
                <form class="cn-form" @submit.prevent="read(typed)">
                    <template v-if="look">
                        <p>{{ look.error }}</p>
                        <template v-if="look.noRepository">
                            <p>Reel works on commits, so the folder needs a repository first. Look at what goes into it: keys and passwords do not belong there. In the folder:</p>
                            <Command text="git init -b main" />
                            <p class="c2">Then list in <code>.gitignore</code> what is to stay out, and make the first commit.</p>
                        </template>
                    </template>
                    <div class="folder">
                        <label class="c3" :for="field">Folder of the repository</label>
                        <!-- Not a type of "text": a password manager takes a form with one such field for a sign-in, whatever autocomplete says. -->
                        <input :id="field" v-model="typed" type="search" role="textbox" name="folder" class="field" placeholder="~/code/app" autocomplete="off" spellcheck="false" />
                        <button type="button" class="btn" :disabled="choosing" @click="choose">{{ choosing ? 'Choosing' : 'Choose…' }}</button>
                    </div>
                    <p v-if="windowFailed" class="tone-fail" role="alert">{{ windowFailed }}</p>
                    <p v-if="failed" class="tone-fail" role="alert">{{ failed }}</p>
                    <p v-if="add.refusal.value" class="tone-fail" role="alert">{{ add.refusal.value }}</p>
                    <div class="actions">
                        <button type="submit" class="btn primary" :disabled="!typed.trim()">{{ look || failed ? 'Look again' : 'Look at the folder' }}</button>
                        <button v-if="look?.add" type="button" class="btn" :disabled="add.busy.value" @click="addIt">{{ add.busy.value ? 'Adding' : 'Add without changing it' }}</button>
                    </div>
                </form>
            </div>
            <ConnectPlan
                v-else-if="look?.state === 'plan' && look.plan" :key="shown" :name="look.name" :plan="look.plan" :moved="look.moved" :request="forgeWords(look.forge ?? undefined).request"
                :refusal="refusal || add.refusal.value" :busy="connecting" :add="look.add" :adding="add.busy.value" @connect="connect" @add="addIt"
            />
            <template v-else-if="look?.state === 'bare'">
                <div class="content">
                    <div class="cn-lead">
                        <h2>{{ look.name }} has no Jig</h2>
                        <p>Reel cannot connect a folder without Jig yet. Nothing was changed.</p>
                        <p v-if="add.refusal.value" class="tone-fail" role="alert">{{ add.refusal.value }}</p>
                    </div>
                </div>
                <div class="cn-bar">
                    <p class="c2">{{ look.add ? 'It opens on its Settings.' : look.project ? 'It is one of your projects already.' : '' }}</p>
                    <div class="actions">
                        <button v-if="look.add" type="button" class="btn primary" :disabled="add.busy.value" @click="addIt">{{ add.busy.value ? 'Adding' : 'Add without changing it' }}</button>
                        <Link v-else-if="look.project" class="btn primary" :href="'/projects/' + look.project">Open the project</Link>
                        <button v-else type="button" class="btn primary" @click="read(look.path)">Look again</button>
                    </div>
                </div>
            </template>
            <ConnectMerge v-else-if="look" :key="'m' + shown" :look="look" :adding="add.busy.value" :refusal="add.refusal.value" @again="read(look.path)" @add="addIt" />
        </main>
    </div>
</template>
