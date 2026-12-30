<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { ask, tell, useAction } from '../actions'
import { called, stands } from '../boardSetup'
import { web, type Look, type Request, type Sent } from '../connect'
import { forgeWords } from '../forge'
import ChooseAccount from './ChooseAccount.vue'
import Command from './Command.vue'
import Window from './Window.vue'

/** The question before a connection is taken back: each thing that goes, or why it cannot be told. */
const props = defineProps<{ look: Look }>()
const emit = defineEmits<{ close: []; taken: [] }>()

const forge = computed(() => forgeWords(props.look.forge ?? undefined))
const on = computed(() => props.look.branch?.on ?? 'main')
const commit = props.look.branch?.commit ?? ''

const at = ref<Request | null>(null)
const busy = ref(false)
const failed = ref('')
const logins = ref<string[]>([])
const service = ref('')
const chosen = ref('')
const gone = new AbortController()
onBeforeUnmount(() => gone.abort())

/** The press is offered only where all that would go is known. */
const known = computed(() => !!at.value && ['ours', 'none'].includes(at.value.remote) && ['none', 'open', 'closed', 'unattributed'].includes(at.value.pull))

function which(accounts: string[], of: string) {
    logins.value = accounts
    service.value = of
}

async function askForge() {
    at.value = null
    logins.value = []
    let got: Request
    try {
        const account = chosen.value && '&account=' + encodeURIComponent(chosen.value)
        got = await ask<Request>('/connect/request?path=' + encodeURIComponent(props.look.path) + account)
    } catch {
        got = { error: 'Reel does not answer, so the forge was not asked.', remote: '', pull: '', url: '' }
    }
    at.value = got
    if (got.accounts?.length) which(got.accounts, got.service ?? '')
}
onMounted(askForge)

async function takeBack() {
    if (busy.value || !at.value) return
    busy.value = true
    failed.value = ''
    const { remote, pull, url } = at.value
    try {
        const got = await tell<Sent>('/connect/take-back', gone.signal, {
            path: props.look.path, account: chosen.value, commit, sent: remote === 'ours', pull: pull === 'open' ? url : '',
        })
        if (got.accounts?.length) which(got.accounts, got.service)
        else if (got.error) {
            failed.value = got.error
            // What is there may be other than what was named by now.
            await askForge()
        } else emit('taken')
    } catch {
        if (!gone.signal.aborted) failed.value = 'Reel does not answer, so it is not known what was removed. Look again.'
    } finally {
        busy.value = false
    }
}

// A project of the list is asked as its own account, so the choice is made its account first.
const account = useAction()
function choose(login: string) {
    if (!props.look.project) {
        chosen.value = login
        return void askForge()
    }
    account.post('/projects/' + props.look.project + '/account', { login }, {
        onSuccess: () => void setTimeout(() => void askForge()),
    })
}
</script>

<template>
    <Window :title="`Take the connection of ${look.name} back?`" shade @close="busy || emit('close')">
        <p v-if="!at" class="c2" role="status">Asking what the forge holds</p>
        <template v-else-if="known">
            <p>This goes:</p>
            <ul>
                <li v-if="at.pull === 'open'">The {{ forge.request }} <a v-if="web(at.url)" :href="at.url" target="_blank" rel="noopener">{{ at.url }}</a> is closed</li>
                <li v-if="at.remote === 'ours'">The branch <code>reel/attach</code> on {{ forge.service }}, commit <code>{{ commit.slice(0, 7) }}</code></li>
                <li>The branch <code>reel/attach</code> in this folder, commit <code>{{ commit.slice(0, 7) }}</code></li>
                <li v-if="look.noted">The folder’s place under “Being connected”</li>
            </ul>
            <p>Your files, <code>{{ on }}</code> and every other branch stay as they are.</p>
            <p v-if="look.place"><template v-if="look.place.state === 'asked'">If it was made, </template>{{ called(look.place) }} at {{ stands(look.place) }} stays: Reel removes nothing there.</p>
            <p v-if="at.remote === 'none'" class="c2">{{ at.noOrigin ? 'The folder has no remote named origin, so no server is asked.' : `The branch is not on ${forge.service}.` }}</p>
        </template>
        <template v-else-if="!logins.length">
            <template v-if="at.pull === 'merged'">
                <p>The {{ forge.request }} is merged, so the connection stays. Bring <code>{{ on }}</code> up to date, then look again:</p>
                <Command text="git pull" />
            </template>
            <template v-else>
                <p v-if="at.remote === 'other'">The branch <code>reel/attach</code> on {{ forge.service }} holds another commit than Reel’s, so nothing is removed. Look at it there first.</p>
                <template v-else>
                    <p>{{ at.error || `${forge.service} did not say what it holds. Try again in a moment.` }}</p>
                    <p>Where you know that nothing of it is wanted, remove it here and on the server:</p>
                    <Command text="git branch -D reel/attach" />
                    <Command text="git push origin --delete reel/attach" />
                </template>
            </template>
        </template>
        <p v-if="failed" class="tone-fail" role="alert">{{ failed }}</p>
        <p v-if="account.refusal.value" class="tone-fail" role="alert">{{ account.refusal.value }}</p>
        <template v-if="logins.length">
            <p class="c2">Choose the {{ service || forge.service }} account.</p>
            <ChooseAccount :logins="logins" :busy="busy || account.busy.value" @choose="choose" />
        </template>
        <div class="actions">
            <button v-if="known" type="button" class="btn danger" :disabled="busy" @click="takeBack">{{ busy ? 'Taking it back' : 'Take it back' }}</button>
            <button type="button" class="btn ghost" :disabled="busy" @click="emit('close')">Cancel</button>
        </div>
    </Window>
</template>
