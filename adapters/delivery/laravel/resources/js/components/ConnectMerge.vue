<script setup lang="ts">
import { Link, router } from '@inertiajs/vue3'
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { ask, tell, useAction } from '../actions'
import { web, type Look, type Request, type Sent } from '../connect'
import { forgeWords } from '../forge'
import ChooseAccount from './ChooseAccount.vue'
import Command from './Command.vue'
import ConnectTakeBack from './ConnectTakeBack.vue'
import Icon from './Icon.vue'

/**
 * A folder that has its branch, or needs none any more: how the branch gets into the default one, and
 * the way out where it cannot.
 */
const props = defineProps<{ look: Look; adding: boolean; refusal: string }>()
const emit = defineEmits<{ again: []; add: []; taken: []; chosen: [account: string] }>()

const forge = computed(() => forgeWords(props.look.forge ?? undefined))
const state = computed(() => props.look.state)
const waiting = computed(() => state.value === 'waits' || state.value === 'behind')
const on = computed(() => props.look.branch?.on ?? 'main')

const request = ref<Request | null>(null)
const asking = ref(false)
const sending = ref(false)
const failed = ref('')
const logins = ref<string[]>([])
const service = ref('')
const opened = ref('')
const gone = new AbortController()
onBeforeUnmount(() => gone.abort())

async function askForge() {
    asking.value = true
    try {
        request.value = await ask<Request>('/connect/request?path=' + encodeURIComponent(props.look.path))
    } catch {
        request.value = { error: 'Reel does not answer, so the forge was not asked.', remote: '', pull: '', url: '' }
    } finally {
        asking.value = false
    }
}
// Asked where nothing can be sent from here too: an open request is said, whatever bars another.
onMounted(() => {
    if (waiting.value) void askForge()
})

const link = computed(() => opened.value || (request.value?.pull === 'open' ? web(request.value.url) : ''))
const closed = computed(() => !opened.value && request.value?.pull === 'closed')
const merged = computed(() => !opened.value && request.value?.pull === 'merged')
/** Whether the forge said what it holds of the branch: where it did not, a request may be open there. */
const heard = computed(() => !!request.value && ['none', 'ours'].includes(request.value.remote) && ['none', 'open', 'closed', 'merged', 'unattributed'].includes(request.value.pull))
/** What of the forge's stays beside the branch where the folder is added as it is. */
const staying = computed(() => {
    if (link.value) return `, and so does its open ${forge.value.request}`
    return asking.value || !request.value || heard.value ? '' : `, and so does its ${forge.value.request} if one is open`
})
const canOpen = computed(() => waiting.value && !props.look.barred && !link.value && !closed.value && !merged.value)
const held = computed(() => (props.look.unpushed.length ? `Push ${on.value} first: the commits below would go out with the branch.` : ''))

async function send(account = '') {
    if (sending.value) return
    sending.value = true
    failed.value = ''
    logins.value = []
    try {
        const got = await tell<Sent>('/connect/send', gone.signal, { path: props.look.path, account, commit: props.look.branch?.commit ?? '' })
        if (got.accounts?.length) {
            logins.value = got.accounts
            service.value = got.service
        } else if (got.error) failed.value = got.error
        else opened.value = web(got.url)
    } catch {
        if (!gone.signal.aborted) failed.value = `Reel does not answer, so it is not known whether the ${forge.value.request} was opened. Look again.`
    } finally {
        sending.value = false
    }
}

// A project of the list is sent as its own account, so the choice is made its account first.
const account = useAction()
function choose(login: string) {
    if (!props.look.project) {
        emit('chosen', login)
        return void send(login)
    }
    account.post('/projects/' + props.look.project + '/account', { login }, {
        // After the request that chose has ended.
        onSuccess: () => {
            emit('chosen', login)
            setTimeout(() => void send())
        },
    })
}

const takingBack = ref(false)

const forgetting = ref(false)
async function forget() {
    forgetting.value = true
    try {
        const got = await tell<Sent>('/connect/forget', gone.signal, { path: props.look.path })
        if (got.error) failed.value = got.error
        else router.visit('/')
    } catch {
        failed.value = 'Reel does not answer; nothing is known to have changed.'
    } finally {
        forgetting.value = false
    }
}
</script>

<template>
    <div class="content">
        <div class="cn-lead">
            <template v-if="waiting">
                <h2>{{ look.name }} is ready to be merged</h2>
                <p>One commit, <code>{{ look.branch?.commit.slice(0, 7) }}</code>, is on the branch <code>reel/attach</code>. Your folder is as it was. It joins your projects once <code>{{ on }}</code> has this commit and you add it.</p>
                <p class="c2">Files in the commit: {{ look.branch?.files }}.</p>
                <p v-if="state === 'behind'"><b><code>{{ on }}</code> moved on since the commit was made.</b> If the merge conflicts, take the connection back, then connect again.</p>
            </template>
            <template v-else-if="state === 'old'">
                <h2>{{ look.name }}: an earlier connection is in the way</h2>
                <p>The branch <code>reel/attach</code> holds a connection made before: it was merged and taken back, or it was made from a commit that <code>{{ on }}</code> does not have. Reel leaves it as it is.</p>
                <p>Remove it, then look again:</p>
                <Command text="git branch -D reel/attach" />
                <p class="c2">If it was sent to the server and is still there, remove it there too:</p>
                <Command text="git push origin --delete reel/attach" />
            </template>
            <template v-else-if="state === 'foreign'">
                <h2>{{ look.name }} cannot be connected yet</h2>
                <p>The name <code>reel/attach</code> is taken by a branch that Reel did not make. Reel does not touch it. Nothing was changed.</p>
                <p>Give your branch another name, then look again:</p>
                <Command text="git branch -m reel/attach reel-attach-kept" />
            </template>
            <template v-else-if="state === 'pull'">
                <h2>{{ look.name }} is connected on the server</h2>
                <p>The connection is merged there and your folder has not got it. Bring <code>{{ on }}</code> up to date, then look again:</p>
                <Command text="git pull" />
            </template>
            <template v-else>
                <h2>{{ look.name }}</h2>
                <p>Reel is connected to this project already: <code>{{ on }}</code> has its record. Nothing has to change in the folder.</p>
                <p v-if="look.branch?.board && look.add">This project describes a board. Its settings open next: Reel moves no card until you allow it there.</p>
                <p class="c2">Its knowledge and settings come from the project. Your tasks, your queue and how far Reel may go are yours, on this Mac.</p>
            </template>
        </div>
        <slot />
        <template v-if="waiting">
            <section aria-label="Or by hand">
                <h2 class="queue-head">{{ canOpen || link ? 'Or by hand' : 'By hand' }}</h2>
                <div class="cn-ask">
                    <p>Without a {{ forge.request }}, in the folder of the project:</p>
                    <Command :text="state === 'behind' ? 'git merge reel/attach' : 'git merge --ff-only reel/attach'" />
                    <p v-if="look.noted" class="c2">“Forget it” takes the folder off Reel’s list and leaves the branch. “Take it back” removes it too.</p>
                </div>
            </section>
            <section v-if="look.unpushed.length" aria-label="Not pushed">
                <h2 class="queue-head">Not pushed <span class="c3">{{ look.unpushed.length }}</span></h2>
                <ul>
                    <li v-for="c in look.unpushed" :key="c.hash" class="cn-row"><div><code>{{ c.hash.slice(0, 7) }}</code></div><p>{{ c.title }}</p></li>
                </ul>
            </section>
        </template>
    </div>
    <div :class="waiting ? 'dock cn-dock' : 'cn-bar'">
        <div>
            <template v-if="waiting">
                <p class="dock-kicker tone-wait"><Icon name="waiting" />Waiting for the merge</p>
                <p v-if="asking" class="c2" role="status">Asking what the forge holds</p>
                <p v-else-if="sending" class="c2" role="status">Opening the {{ forge.request }}</p>
                <p v-else-if="link" role="status">The {{ forge.request }} is open. Your team merges it, Reel never does.</p>
                <p v-else-if="closed">The {{ forge.request }} was closed without a merge. To connect again, take the connection back, then connect.</p>
                <template v-else-if="merged">
                    <p>The {{ forge.request }} is merged. Bring <code>{{ on }}</code> up to date, then look again:</p>
                    <Command text="git pull" />
                </template>
                <p v-else-if="look.barred">{{ look.barred }}</p>
                <p v-else class="c2">{{ held || `Reel sends the branch and opens the ${forge.request}. Your team merges it, Reel never does.` }}</p>
                <p v-if="request?.error && !look.barred" class="tone-fail" role="alert">{{ request.error }}</p>
                <p v-else-if="canOpen && request?.pull === 'unknown'" class="c2">The forge did not say whether there is a {{ forge.request }} already.</p>
                <p v-if="look.add" class="c2">“Add without changing it” adds the folder as it is now. The branch reel/attach stays{{ staying }}.</p>
            </template>
            <p v-if="failed" class="tone-fail" role="alert">{{ failed }}</p>
            <p v-if="account.refusal.value" class="tone-fail" role="alert">{{ account.refusal.value }}</p>
            <p v-if="refusal" class="tone-fail" role="alert">{{ refusal }}</p>
            <template v-if="logins.length">
                <p class="c2">Choose the {{ service || forge.service }} account.</p>
                <ChooseAccount :logins="logins" :busy="sending || account.busy.value" @choose="choose" />
            </template>
        </div>
        <div class="actions">
            <button v-if="look.add && state !== 'connected'" type="button" class="btn" :disabled="adding" @click="emit('add')">{{ adding ? 'Adding' : 'Add without changing it' }}</button>
            <button v-if="waiting && failed" type="button" class="btn" @click="emit('again')">Look again</button>
            <button v-if="look.noted" type="button" class="btn" :disabled="forgetting || sending" @click="forget">{{ forgetting ? 'Forgetting' : 'Forget it' }}</button>
            <button v-if="waiting" type="button" class="btn" :disabled="sending" @click="takingBack = true">Take it back</button>
            <button v-if="canOpen" type="button" class="btn primary" :disabled="sending || asking || !!held" @click="send()">{{ sending ? 'Opening' : 'Open a ' + forge.request }}</button>
            <a v-else-if="link" class="btn primary" :href="link" target="_blank" rel="noopener">See the {{ forge.request }}</a>
            <button v-else-if="state === 'connected' && look.add" type="button" class="btn primary" :disabled="adding" @click="emit('add')">{{ adding ? 'Adding' : 'Add to my projects' }}</button>
            <Link v-else-if="state === 'connected' && look.project" class="btn primary" :href="'/projects/' + look.project">Open the project</Link>
            <button v-else type="button" class="btn primary" @click="emit('again')">Look again</button>
        </div>
    </div>
    <ConnectTakeBack v-if="takingBack" :look="look" @close="takingBack = false" @taken="emit('taken')" />
</template>
