<script setup lang="ts">
import { ref, watch } from 'vue'
import { ask, useAction } from '../actions'
import type { Level, Project, TaskList } from '../types'
import Window from './Window.vue'

/** The button that opens the project's tasks, and starts a run of one. */
const props = defineProps<{ project: Project }>()

const open = ref(false)
const list = ref<TaskList>()
const failed = ref('')
/** The logins to choose from, while there is a choice to make. */
const logins = ref<string[]>([])
/** The task whose start waits for the account. */
const waiting = ref('')
const starting = ref('')
const { busy, refusal, post } = useAction()
/** The levels are open to choose from. */
const choosing = ref(false)
/** Merging was picked and waits for its own yes. */
const confirming = ref(false)

const levels: { level: Level; name: string; means: string }[] = [
    { level: 'ask', name: 'Show me first', means: 'Shows what would be sent and waits.' },
    { level: 'commit', name: 'Commit', means: 'A branch in this repository. Nothing is sent; works without GitHub.' },
    { level: 'branch', name: 'Branch', means: 'Pushed. You open the pull request.' },
    { level: 'pull_request', name: 'Pull request', means: 'Opened for you. You merge.' },
    { level: 'merge', name: 'Merge', means: 'Merges when every check passed.' },
]

const address = (path: string) => '/projects/' + props.project.id + path

// Read when the list is opened and after it changed something, not on every live refresh.
async function load() {
    failed.value = ''
    try {
        list.value = await ask<TaskList>(address('/tasks'))
    } catch {
        failed.value = 'The tasks could not be read. Check that Reel runs, then open the list again.'
    }
}

function show() {
    open.value = true
    list.value = undefined
    logins.value = []
    waiting.value = ''
    refusal.value = ''
    confirming.value = false
    choosing.value = false
    load()
}
watch(
    () => props.project.id,
    () => (open.value = false),
)

function start(task: string) {
    starting.value = task
    logins.value = []
    post(
        address('/runs'),
        { task },
        {
            onSuccess: () => (open.value = false),
            onError: (errors) => {
                if (!errors.accounts) return void load()
                waiting.value = task
                logins.value = errors.accounts.split(',')
            },
        },
    )
}

function pick(level: Level) {
    confirming.value = level === 'merge' && list.value?.reach !== 'merge'
    if (!confirming.value && level !== list.value?.reach) reach({ level })
}

function reach(data: { level: Level; confirmed?: boolean }) {
    post(address('/reach'), data, {
        onSuccess: () => {
            confirming.value = false
            choosing.value = false
            // A commit needs no account, so there is none to choose any more.
            if (data.level === 'commit') {
                logins.value = []
                waiting.value = ''
            }
            load()
        },
    })
}

async function change() {
    refusal.value = ''
    waiting.value = ''
    try {
        const got = await ask<{ logins: string[]; error: string }>(address('/accounts'))
        logins.value = got.logins
        if (got.error) refusal.value = got.error
        else if (!got.logins.length) refusal.value = 'No GitHub account is known here. Sign in with: gh auth login'
    } catch {
        refusal.value = 'The accounts could not be read. Try again.'
    }
}

function choose(login: string) {
    const task = waiting.value
    post(address('/account'), { login }, {
        onSuccess: () => {
            logins.value = []
            waiting.value = ''
            // After the request that chose has ended, or the next one is taken for a second press.
            setTimeout(() => (task ? start(task) : load()))
        },
    })
}
</script>

<template>
    <button type="button" class="btn run-task-button" @click="show">Run a task</button>
    <Window v-if="open" title="Run a task" @close="open = false">
        <p v-if="refusal" class="tone-fail" role="alert">{{ refusal }}</p>
        <div v-if="logins.length" class="accounts">
            <p>Send the work of this project as:</p>
            <div class="actions">
                <button v-for="login in logins" :key="login" type="button" class="btn" :aria-pressed="list?.account === login" :disabled="busy" @click="choose(login)">{{ login }}</button>
            </div>
        </div>
        <p v-if="busy && starting" class="c2" role="status">Starting {{ starting }}. Reel asks git and GitHub first, which takes a few seconds.</p>
        <p v-if="failed" class="tone-fail" role="alert">{{ failed }}</p>
        <p v-else-if="!list" class="c2" role="status">Reading the tasks</p>
        <template v-else>
            <p v-if="list.error" class="tone-fail">{{ list.error }}</p>
            <div class="reach" role="group" aria-label="Reel goes as far as">
                <p>
                    Reel goes as far as: <b>{{ levels.find((l) => l.level === list?.reach)?.name }}</b>
                    <button type="button" class="btn ghost small" :aria-expanded="choosing" :disabled="busy" @click="((choosing = !choosing), (confirming = false))">{{ choosing ? 'Keep it' : 'Change level' }}</button>
                </p>
                <ol v-if="choosing" class="levels">
                    <li v-for="l in levels" :key="l.level">
                        <button type="button" class="option" :aria-pressed="list.reach === l.level" :disabled="busy" @click="pick(l.level)">
                            <b>{{ l.name }}</b>
                            <span class="c2">{{ l.means }}</span>
                        </button>
                    </li>
                </ol>
                <div v-if="confirming" class="confirm" role="alert">
                    <p>
                        With Merge, what Reel changes goes wherever the main branch goes, a deployment included, without
                        anybody reading it first. No protection of the branch is passed by.
                    </p>
                    <div class="actions">
                        <button type="button" class="btn" :disabled="busy" @click="reach({ level: 'merge', confirmed: true })">Merge when checks pass</button>
                        <button type="button" class="btn" :disabled="busy" @click="confirming = false">Keep as it was</button>
                    </div>
                </div>
            </div>
            <div v-if="!list.tasks.length && !list.error">
                <h3>No tasks yet</h3>
                <p class="c2">Reel looks for task folders in <code>{{ list.dir }}</code>.</p>
            </div>
            <ul v-else class="tasks">
                <li v-for="task in list.tasks" :key="task.id">
                    <button type="button" class="task" :disabled="busy || !!task.why || !!list.error" @click="start(task.id)">
                        <b>{{ task.id }}</b>
                        <span>{{ task.title }}</span>
                        <span v-if="task.class" class="tag">{{ task.class }}</span>
                    </button>
                    <span v-if="task.why" class="c3">{{ task.why }}</span>
                </li>
            </ul>
            <p v-if="list.reach !== 'commit'" class="c3">
                {{ list.account ? 'Work is sent as ' + list.account + '.' : 'No account is chosen.' }}
                <button type="button" class="btn ghost small" :disabled="busy" @click="change">{{ list.account ? 'Change' : 'Choose' }}</button>
            </p>
        </template>
    </Window>
</template>
