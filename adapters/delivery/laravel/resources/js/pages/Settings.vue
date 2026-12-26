<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { Link } from '@inertiajs/vue3'
import { ask } from '../actions'
import AppLayout from '../components/AppLayout.vue'
import CheckPlace from '../components/CheckPlace.vue'
import Command from '../components/Command.vue'
import HomeTools from '../components/HomeTools.vue'
import ProjectScripts from '../components/ProjectScripts.vue'
import SettingRow from '../components/SettingRow.vue'
import TeamSettings from '../components/TeamSettings.vue'
import { connectAt } from '../connect'
import { forgeWords } from '../forge'
import { levelMeans, levels } from '../levels'
import { useSetting, type Own, type Team, type TeamChange } from '../settings'
import { frameProps, reload, useLive } from '../socket'
import type { Accounts, Frame } from '../types'
import '../../css/settings.css'

const props = defineProps<Frame & { own: Own; team: Team; teamChange?: TeamChange | null }>()

const address = (path: string) => '/projects/' + props.project.id + path
// The words of the project's forge; `forge` below is what came with the logins.
const said = computed(() => forgeWords(props.forge))

// The team's part is read from git and the forge, so a refresh of the frame leaves it alone.
const connection = useLive({
    project: props.project.id,
    run: () => '',
    request: () => ({ only: [...frameProps, 'own', 'teamChange'] }),
})

const level = useSetting({ path: () => address('/reach'), body: (value) => ({ level: value }), error: 'autopilot', stored: () => props.autopilot.reach })
const parallel = useSetting({ path: () => address('/settings/parallel'), body: (value) => ({ value }), error: 'parallel', stored: () => String(props.own.parallel) })
const wait = useSetting({ path: () => address('/settings/checks_wait'), body: (value) => ({ value }), error: 'checks_wait', stored: () => String(props.own.checksWait) })
const account = useSetting({ path: () => address('/account'), body: (value) => ({ login: value }), error: 'start', stored: () => props.own.account })
const depth = useSetting({ path: () => address('/settings/route_depth'), body: (value) => ({ value }), error: 'route_depth', stored: () => props.own.depth ?? 'full' })
const access = useSetting({ path: () => address('/settings/check_access'), body: (value) => ({ value }), error: 'check_access', stored: () => props.own.access ?? 'closed' })
const conversations = useSetting({ path: () => address('/settings/conversations'), body: (value) => ({ value }), error: 'conversations', stored: () => props.own.conversations ?? 'one' })
const fields = { conversations: conversations.value, level: level.value, access: access.value, depth: depth.value, parallel: parallel.value, wait: wait.value, account: account.value }

/** The logins known here for the project's forge; null while they are asked. */
const logins = ref<string[] | null>(null)
const unknown = ref('')
/** The forge's name and the command that signs an account in, told with the logins. */
const forge = ref({ service: '', signIn: '' })
const choices = computed(() => {
    const known = logins.value ?? []
    return props.own.account && !known.includes(props.own.account) ? [props.own.account, ...known] : known
})
onMounted(async () => {
    try {
        const got = await ask<Accounts>(address('/accounts'))
        logins.value = got.logins
        forge.value = got
        unknown.value = got.error
    } catch {
        logins.value = []
        unknown.value = 'The accounts could not be read. Reload the page to try again.'
    }
})

const base = ref('')
async function askBase() {
    base.value = ''
    if (!props.team.askBase) return
    try {
        base.value = (await ask<{ holds: string }>(address('/settings/base'))).holds
    } catch {
        base.value = `git.base_branch could not be compared with the default branch on ${said.value.service}. Reload the page to try again.`
    }
}
watch(() => [props.team.askBase, props.team.commit, props.autopilot.reach], askBase, { immediate: true })
// What holds runs back depends on the level, which may be moved elsewhere.
watch(
    () => props.autopilot.reach,
    () => reload(['team']),
)
</script>

<template>
    <AppLayout :frame="$props" :connection="connection" section="settings">
        <template #title><h1>Settings</h1></template>
        <div class="settings">
            <section aria-labelledby="own-settings">
                <h2 id="own-settings">Your settings for {{ project.name }}</h2>
                <p class="set-note c3">On this Mac only. Each one is saved as soon as you change it.</p>
                <table class="set-table">
                    <tbody>
                        <SettingRow v-if="own.jig" name="Connect project">
                            <Link :href="connectAt(project.path)">Connect this folder</Link>
                            <template #means>Jig runs this project. Reel can take its place in one commit, once you have seen what changes.</template>
                        </SettingRow>
                        <SettingRow name="Level" field="set-level" :refusal="level.refusal()">
                            <select id="set-level" v-model="fields.level.value" class="field" :disabled="level.busy.value" @change="level.save()">
                                <option v-for="l in levels(said)" :key="l.level" :value="l.level">{{ l.name }}</option>
                            </select>
                            <template #means>How far Reel takes the work. {{ levelMeans(autopilot.reach) }}</template>
                        </SettingRow>
                        <SettingRow name="Route depth" field="set-depth" :refusal="depth.refusal()">
                            <select id="set-depth" v-model="fields.depth.value" class="field" :disabled="depth.busy.value" @change="depth.save()">
                                <option value="full">Full</option>
                                <option value="lean">Lean</option>
                            </select>
                            <template #means>How much of its route a task takes unless it says so itself. Lean leaves out the plan of a T2 task.</template>
                        </SettingRow>
                        <SettingRow name="Conversations" field="set-conversations" :refusal="conversations.refusal()">
                            <select id="set-conversations" v-model="fields.conversations.value" class="field" :disabled="conversations.busy.value" @change="conversations.save()">
                                <option value="one">One for the whole task</option>
                                <option value="new">A new one every time</option>
                            </select>
                            <template #means>
                                What the agent you talk with remembers. One for the whole task: the talk about the new task, its design and every
                                later stage goes on as one, and Reel keeps what was said on this Mac until the task is over. A new one every
                                time: it knows only what you agreed on before, and nothing said is kept.
                            </template>
                        </SettingRow>
                        <SettingRow v-if="own.accessClosedBy" name="Access of checks">
                            Closed
                            <template #means>{{ own.accessClosedBy }}</template>
                        </SettingRow>
                        <SettingRow v-else name="Access of checks" field="set-access" :refusal="access.refusal()">
                            <select id="set-access" v-model="fields.access.value" class="field" :disabled="access.busy.value" @change="access.save()">
                                <option value="closed">Closed</option>
                                <option value="open">Open</option>
                            </select>
                            <template #means>
                                What the checks of a task reach on this Mac when they run on it; checks in a container do not use it. Closed: no port. Open: every port but Reel's own, so code of a task
                                can read and change what listens there without a password, such as a local database, and a port its test opens
                                answers on your local network too. Through a service on this Mac that has a way out, that code may reach the
                                internet. A second Reel on this Mac, Reel Next, is closed to it, but for the proxies of its agents. Open checks run one at a time, and the agent's rights
                                stay as they are. A check the sandbox refuses is left to CI, and Reel asks you before it merges such a run.
                            </template>
                        </SettingRow>
                        <SettingRow name="Tasks at a time" field="set-parallel" :refusal="parallel.refusal()">
                            <input id="set-parallel" v-model="fields.parallel.value" type="text" inputmode="numeric" class="field set-number" autocomplete="off" :disabled="parallel.busy.value" @change="parallel.save()" />
                            <template #means>Runs of the autopilot in this project at once, 1 to 64.</template>
                        </SettingRow>
                        <SettingRow name="Wait for checks" field="set-wait" :refusal="wait.refusal()">
                            <span class="set-unit">
                                <input id="set-wait" v-model="fields.wait.value" type="text" inputmode="numeric" class="field set-number" autocomplete="off" :disabled="wait.busy.value" @change="wait.save()" />
                                <span class="c3">minutes</span>
                            </span>
                            <template #means>How long a {{ said.request }}'s checks are waited on before a merge is given up, 1 to 1440.</template>
                        </SettingRow>
                        <SettingRow :name="forge.service ? `${forge.service} account` : 'Account'" field="set-account" :refusal="account.refusal()">
                            <p v-if="logins === null" class="c2" role="status">Reading the accounts</p>
                            <select v-else id="set-account" v-model="fields.account.value" class="field" :disabled="account.busy.value" @change="account.save()">
                                <option value="">Not chosen</option>
                                <option v-for="login in choices" :key="login" :value="login">{{ login }}</option>
                            </select>
                            <template #means>
                                The account the project's work is sent as.
                                <span v-if="unknown" class="tone-fail">{{ unknown }}</span>
                                <span v-else-if="logins && !logins.length">No {{ forge.service }} account is known here. Sign in with <Command :text="forge.signIn" /></span>
                            </template>
                        </SettingRow>
                    </tbody>
                </table>
            </section>
            <CheckPlace :key="project.id" :address="address('')" />
            <HomeTools :key="project.id" :address="address('')" />
            <ProjectScripts :key="project.id" :address="address('')" />
            <TeamSettings :key="project.id" :team="team" :base="base" :change="teamChange ?? null" :address="address('')" :level="autopilot.reach" />
        </div>
    </AppLayout>
</template>
