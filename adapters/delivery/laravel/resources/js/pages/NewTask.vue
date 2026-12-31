<script setup lang="ts">
import { Link } from '@inertiajs/vue3'
import { computed, nextTick, ref } from 'vue'
import { useAction } from '../actions'
import AgentDialog from '../components/AgentDialog.vue'
import AppLayout from '../components/AppLayout.vue'
import ChooseAccount from '../components/ChooseAccount.vue'
import Icon from '../components/Icon.vue'
import IssueField from '../components/IssueField.vue'
import TaskForm from '../components/TaskForm.vue'
import TaskRoute from '../components/TaskRoute.vue'
import { emptyDraft, useDraft } from '../draft'
import { forgeWords } from '../forge'
import { afterQueue, manualRun, runnable } from '../queued'
import { frameProps, useLive } from '../socket'
import { taskId } from '../taskId'
import type { BreakageDraft, Frame, Queued, Routes, Tracker } from '../types'

const props = defineProps<Frame & { routes: Routes; queued: Queued | null; startable: string; tracker?: Tracker; breakage?: BreakageDraft | null; breakageGone?: string }>()

const connection = useLive({ project: props.project.id, run: () => '', request: () => ({ only: frameProps }) })

// Read once: the form stays the one the page was opened with.
const breakage = props.breakage
const { draft, clear } = useDraft(props.project.id, breakage ? breakage.run + '.' + breakage.node : '')
if (breakage && JSON.stringify(draft) === JSON.stringify(emptyDraft())) {
    Object.assign(draft, { title: breakage.title, goal: breakage.goal, depth: breakage.depth, priority: breakage.priority })
}
const { busy, refusal, post } = useAction()
const address = (path: string) => '/projects/' + props.project.id + path
const forge = computed(() => forgeWords(props.forge))

// Kept here: the next live refresh brings the page's errors anew, without these.
const errors = ref<Record<string, string>>({})
/** The logins to choose from, while there is a choice to make. */
const logins = ref<string[]>([])
/** The request on its way is to start the task. */
const starting = ref(false)
// What the last creation asked for, kept while the account is chosen, however often that is refused.
let asked = false

function edited(field: string) {
    delete errors.value[field]
}

const startPossible = computed(() => !props.startable && !props.routes.error && runnable(props.routes, ''))
// The route itself stands far below on a narrow screen, so the button says why it is off.
const unstartable = computed(() => {
    if (props.startable || startPossible.value) return props.startable
    return (props.routes.error ? 'The routes cannot be read' : 'There is no route in this project yet') + ', so this task can only go to the queue.'
})
// Said only while the button it speaks of can be pressed.
const manual = computed(() => (startPossible.value ? manualRun(props.runs) : undefined))

const work = ref<HTMLElement>()
const fields = ['id', 'title', 'goal', 'depth', 'priority']

/** The first field with an error gets the focus; of a row of buttons, the chosen one. */
async function focusError() {
    await nextTick()
    const wrong = work.value?.querySelector<HTMLElement>('[aria-invalid="true"]')
    ;(wrong?.querySelector<HTMLElement>('[aria-pressed="true"]') ?? wrong)?.focus()
}

// A task that exists ends the conversation that was about it.
const dialog = ref<InstanceType<typeof AgentDialog>>()

function create(start: boolean) {
    if (busy.value) return
    errors.value = {}
    logins.value = []
    starting.value = asked = start
    const data = {
        id: draft.id || taskId(draft.title),
        title: draft.title,
        goal: draft.goal,
        depth: draft.depth,
        priority: draft.depth === 'hotfix' ? 0 : draft.priority,
        start,
        talk: draft.talk,
        ...(draft.card && { card: draft.card }),
        ...(breakage && { breakage: breakage.run, node: breakage.node, stop: breakage.stop }),
    }
    post(address('/tasks'), data, {
        fields: 'Nothing was created. Correct the marked fields.',
        onSuccess: async () => {
            clear()
            dialog.value?.done()
            // The message of the queue stands above the form.
            await nextTick()
            work.value?.scrollIntoView?.()
        },
        onError: (refused) => {
            // The task exists: sending the form again would only say that its id is taken.
            if (refused.saved) {
                dialog.value?.done()
                return clear()
            }
            errors.value = Object.fromEntries(fields.filter((f) => refused[f]).map((f) => [f, refused[f]]))
            if (refused.accounts) logins.value = refused.accounts.split(',')
            focusError()
        },
    })
}

function choose(login: string) {
    starting.value = false
    post(address('/account'), { login }, {
        onSuccess: () => {
            logins.value = []
            // After the request that chose has ended, or the next one is taken for a second press.
            setTimeout(() => create(asked))
        },
    })
}
</script>

<template>
    <AppLayout :frame="$props" :connection="connection">
        <template #title><h1>New task</h1></template>

        <div ref="work" class="new-task">
            <p v-if="queued && !refusal" class="banner quiet queued" role="status">{{ afterQueue(queued, routes, autopilot, forge) }}</p>
            <p v-if="breakageGone" class="banner quiet" role="status">{{ breakageGone }}</p>
            <div class="new-grid">
                <AgentDialog ref="dialog" :project="project.id" :draft="draft" :unavailable="startable" @edited="edited" />
                <div class="new-main">
                    <IssueField v-if="tracker" :project="project.id" :tracker="tracker" :draft="draft" @filled="['title', 'id', 'goal'].forEach(edited)" />
                    <TaskForm :draft="draft" :errors="errors" :my-setting="routes.depth" @edited="edited" />
                </div>
                <TaskRoute :routes="routes" :depth="draft.depth || routes.depth" />
            </div>
        </div>

        <template #dock>
            <p v-if="refusal" class="banner fails" role="alert"><Icon name="failed" class="tone-fail" /><span class="banner-text">{{ refusal }}</span></p>
            <div class="new-bar">
                <p v-if="unstartable" class="c2">{{ unstartable }}</p>
                <p v-if="manual && !breakage" class="c2">The run of {{ manual.task }} works in the checkout, so Create and start puts this task in the queue.</p>
                <p v-if="busy && starting" class="c2" role="status">Starting. Reel asks git and {{ forge.service }} first, which takes a few seconds.</p>
                <ChooseAccount v-if="logins.length" :logins="logins" :busy="busy" @choose="choose" />
                <div class="actions">
                    <Link class="btn ghost" :href="'/projects/' + project.id">Cancel</Link>
                    <button type="button" class="btn" :disabled="busy" @click="create(false)">Add to queue</button>
                    <button type="button" class="btn primary" :disabled="busy || !startPossible" @click="create(true)">Create and start</button>
                </div>
            </div>
        </template>
    </AppLayout>
</template>
