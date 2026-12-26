<script setup lang="ts">
import AppLayout from '../components/AppLayout.vue'
import FaultReport from '../components/FaultReport.vue'
import Command from '../components/Command.vue'
import Messages from '../components/Messages.vue'
import ReelItself from '../components/ReelItself.vue'
import NoData from '../components/NoData.vue'
import Programs from '../components/Programs.vue'
import SettingRow from '../components/SettingRow.vue'
import { day } from '../format'
import { onBeforeUnmount } from 'vue'
import { useSetting, type Bot, type Login, type Machine, type Messages as Notices, type Program, type ProgramAnswer, type Reel } from '../settings'
import { frameProps, reload, useLive } from '../socket'
import type { Frame } from '../types'
import '../../css/settings.css'

const props = defineProps<Frame & { reel: Reel; machine: Machine; notices?: Notices; bot?: Bot; login?: Login; programs?: Program[]; answers?: Record<Program['name'], ProgramAnswer> }>()

// The Keychain is asked about its tokens when the page is loaded, not on every live refresh, which
// brings the messages: a new one gets through or does not while the page is open.
const connection = useLive({ project: props.project.id, run: () => '', request: () => ({ only: [...frameProps, 'notices', 'reel'] }) })

// A merge or a sending begins and ends with no event of the journal, so what a stop would cut off is
// also asked for every few seconds.
const asking = setInterval(() => {
    if (connection.value === 'live' && document.visibilityState === 'visible') void reload(['reel'])
}, 3000)
onBeforeUnmount(() => clearInterval(asking))

const parallel = useSetting({ path: () => '/machine/parallel', body: (value) => ({ value }), error: 'machine_parallel', stored: () => String(props.machine.parallel) })
const field = parallel.value

// A token lasts a year, so a day alone would not say which.
const date = (at: string) => day(at) + ' ' + new Date(at).getFullYear()
</script>

<template>
    <AppLayout :frame="$props" :connection="connection" section="machine">
        <template #title><h1>This Mac</h1></template>
        <div class="settings">
            <ReelItself :reel="reel" :login="login" :here="programs?.filter((p) => !p.found).map((p) => p.name)" :now="now" :project="project.id" :going="connection === 'live'" />
            <section aria-labelledby="machine-settings">
                <h2 id="machine-settings">For every project on this Mac</h2>
                <table class="set-table">
                    <tbody>
                        <SettingRow name="Runs at a time" field="set-machine" :refusal="parallel.refusal()">
                            <input id="set-machine" v-model="field" type="text" inputmode="numeric" class="field set-number" autocomplete="off" :disabled="parallel.busy.value" @change="parallel.save()" />
                            <template #means>Runs of the autopilot at once over all projects, 1 to 64. A run you start is not counted.</template>
                        </SettingRow>
                        <SettingRow name="Node token">
                            <NoData v-if="machine.token.state === 'unknown'" :why="machine.token.reason" />
                            <template v-else-if="machine.token.state === 'saved'">Saved {{ date(machine.token.saved!) }}, valid until about {{ date(machine.token.until!) }}</template>
                            <span v-else class="tone-fail">{{ { missing: 'Not saved', expired: 'Expired', unreadable: 'Cannot be told' }[machine.token.state] }}</span>
                            <template #means>
                                <span v-if="machine.token.reason">{{ machine.token.reason }} </span>
                                <span v-else>What the agents of Reel sign in with. It is kept in the Keychain and never shown here. To replace it: </span>
                                <span v-if="machine.token.commands.length" class="set-commands">
                                    <Command v-for="command in machine.token.commands" :key="command" :text="command" />
                                </span>
                            </template>
                        </SettingRow>
                        <SettingRow name="Address">
                            <code>{{ machine.address }}</code>
                            <template #means>Where the page is served. Set by <code>reel serve --port</code>, and for a start at login by <code>reel login on --port</code>.</template>
                        </SettingRow>
                        <SettingRow name="Data folder">
                            <code>{{ machine.data }}</code>
                            <template #means>Where Reel keeps its records and trees. Set by <code>reel serve --data</code>, and for a start at login by <code>reel login on --data</code>.</template>
                        </SettingRow>
                    </tbody>
                </table>
            </section>
            <Programs v-if="programs" :programs="programs" :answers="answers" :mine="login?.mine" />
            <section aria-labelledby="fault-report">
                <h2 id="fault-report">A fault in Reel</h2>
                <FaultReport :project="project.id" />
            </section>
            <Messages v-if="notices && bot" :notices="notices" :bot="bot" />
        </div>
    </AppLayout>
</template>
