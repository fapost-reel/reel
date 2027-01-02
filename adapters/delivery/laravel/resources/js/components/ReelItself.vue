<script setup lang="ts">
/**
 * "Reel itself" on This Mac: which build runs, what a stop would cut off and the last copy of the records. Where
 * there are builds to switch between, it says which release runs, offers a newer one and the way back instead. In
 * next it says that this is next and where stable, which carries the work, is.
 */
import { Link } from '@inertiajs/vue3'
import { computed } from 'vue'
import { useClock } from '../clock'
import { moment } from '../format'
import type { Login, Reel, UnderWay } from '../settings'
import { execution } from '../status'
import { called, short, useSwitching } from '../switching'
import MainLine from './MainLine.vue'
import NoData from './NoData.vue'
import ReleaseNotes from './ReleaseNotes.vue'
import SettingRow from './SettingRow.vue'
import StartAtLogin from './StartAtLogin.vue'
import Status from './Status.vue'

const props = defineProps<{
    reel: Reel
    login?: Login
    now: string
    project: string
    going: boolean
    /** The programs the list of them says are missing here, which "Start at login" then leaves out. */
    here?: string[]
}>()

const clock = useClock(() => props.now, () => props.going)
const { switching, busy, refusal, press } = useSwitching()

const managed = computed(() => (switching.value?.managed ? switching.value : null))
/** Something is under way, so that the press waits for it. */
const waits = computed(() => props.reel.inTheWay.length > 0 || !!managed.value?.busy)
/** What a press that waits waits for: runs alone only end their stages, and go on after the switch. */
const ends = computed(() => (props.reel.inTheWay.length && props.reel.inTheWay.every((w) => w.kind === 'run') ? 'when the stage ends' : 'when it ends'))
const failedOffer = computed(() => !!managed.value?.failed && managed.value.failed.commit === managed.value.offer?.commit)
/** The switch under way is one to main, which has a row of its own. */
const toMain = computed(() => !!managed.value?.phase && managed.value.target === managed.value.main?.commit)
/** The release number of the build that runs, where it is a release. */
const number = computed(() => managed.value?.versions?.[managed.value.current])

function lasted(since: string): string {
    const minutes = Math.floor((clock.value - Date.parse(since)) / 60_000)
    if (minutes < 1) return 'less than a minute'
    if (minutes < 60) return minutes + ' min'
    return minutes < 1440 ? Math.floor(minutes / 60) + ' h' : Math.floor(minutes / 1440) + ' d'
}

/** What is said before and after the name of the run, or of the whole line where there is no run. */
function said(w: UnderWay): [string, string] {
    switch (w.kind) {
        case 'run': return ['', w.stage ? ' is at ' + w.stage : ' is running']
        case 'script': return ['The script ' + w.what + ' of ', ' runs after its merge']
        case 'merge': return w.run ? ['', ' is being merged'] : ['A change of ' + w.what + ' is being merged', '']
        case 'update': return ['The branch of ', ' is being brought up to date']
        case 'send': return ['A change of ' + w.what + ' is being sent', '']
        case 'dialog': return w.run ? ['A conversation about a step of ', ' is open'] : w.what ? ['An agent reads the folder ' + w.what, ''] : ['A dialog about a new task is open', '']
        case 'issue': return ['The issue ' + w.what + ' is being read', '']
        case 'connect': return ['The folder ' + w.what + ' is being connected', '']
        case 'message': return ['A message about ', ' is being sent to its team']
        case 'place': return ['The project ' + w.what + ' is being made in the tracker', '']
        case 'leave': return ['A document is being left out of what ', ' sends']
        case 'board': return ['The cards of the board are being looked at', '']
    }
}

// Another project than the page's is named, and so is the project of a line with no run to open.
const where = (w: UnderWay) => (w.name && (w.project !== props.project || !w.run) ? ' in ' + w.name : '')

const runs = computed(() => props.reel.inTheWay.some((w) => w.kind === 'run'))

function size(bytes: number): string {
    if (bytes < 1000) return bytes + ' B'
    if (bytes < 999_500) return Math.round(bytes / 1000) + ' KB'
    return (bytes / 1_000_000).toFixed(1).replace(/\.0$/, '') + ' MB'
}

const safe = { ...execution('completed'), label: 'Yes' }
const unsafe = { ...execution('running'), label: 'No' }
</script>

<template>
    <section aria-labelledby="reel-itself">
        <h2 id="reel-itself">Reel itself</h2>
        <table v-if="reel.stable" class="set-table">
            <tbody>
                <SettingRow name="Runs now">
                    <span>Next<template v-if="reel.build">, <code>{{ reel.build.version || reel.build.commit }}</code></template></span>
                    <template #means>
                        <template v-if="reel.build">Built from main as it was on {{ moment(reel.build.at) }}<template v-if="reel.build.changed">, with changes that are in no commit</template>. </template>
                        For trying Reel itself: it has its own records and sends no messages.
                    </template>
                </SettingRow>
                <SettingRow name="Stable">
                    <span v-if="reel.stable.runs"><template v-if="reel.stable.build"><code>{{ reel.stable.release || reel.stable.version || reel.stable.build }}</code>, runs</template><template v-else>Runs</template></span>
                    <span v-else>Does not answer</span>
                    <template #means>
                        <template v-if="reel.stable.runs">Your work goes on there, at <code>{{ reel.stable.address }}</code>. A project that stable has cannot be added here.</template>
                        <template v-else>Start it with <code>reel serve</code>; a stable of an earlier build cannot answer. Until it does, no project can be added here and the autopilot takes no task.</template>
                    </template>
                </SettingRow>
            </tbody>
        </table>
        <table v-else-if="managed" class="set-table">
            <tbody>
                <SettingRow name="Runs now">
                    <span>{{ managed.onMain ? 'Main' : 'Stable' }}<template v-if="number">, <code>{{ number }}</code></template><template v-else-if="reel.build">, <code>{{ reel.build.version || reel.build.commit }}</code></template></span>
                    <template #means>
                        <template v-if="reel.build">Built from the commit <code>{{ reel.build.commit }}</code> of main, as it was on {{ moment(reel.build.at) }}.</template>
                        <details v-if="number && managed.news?.length">
                            <summary>What is new in {{ number }}</summary>
                            <ReleaseNotes v-for="n in managed.news" :key="n.version" :text="n.text" />
                        </details>
                    </template>
                </SettingRow>
                <MainLine :managed="managed" :number="number" :waits="waits" :ends="ends" :busy="busy" :refusal="managed.onMain || toMain ? refusal : ''" @press="press" />
                <SettingRow v-if="!managed.onMain && !toMain" name="New release" :refusal="refusal">
                    <template v-if="managed.offer">
                        <code>{{ managed.offer.version }}</code>
                        <p v-if="managed.phase === 'waiting'">
                            <template v-if="reel.inTheWay.length">
                                Waits:
                                <template v-for="(w, i) in reel.inTheWay" :key="w.kind + w.run + w.what + i">
                                    {{ i ? ', ' : '' }}{{ said(w)[0] }}<Link v-if="w.run" :href="'/projects/' + w.project + '/runs/' + w.run">{{ w.task }}</Link>{{ said(w)[1] }}{{ where(w) }} for {{ lasted(w.since) }}</template>
                            </template>
                            <template v-else>Waits for what is under way</template>
                        </p>
                        <p v-else-if="managed.phase === 'trying'">
                            <button type="button" class="btn primary" disabled>Trying it on a copy of your records</button>
                        </p>
                        <p v-else-if="managed.phase === 'stopping'">Switching</p>
                        <template v-else-if="!managed.offer.missing.length">
                            <p v-if="failedOffer" class="tone-fail">Did not start</p>
                            <p>
                                <button v-if="failedOffer" type="button" class="btn" :disabled="busy" @click="press('/reel/switch', { commit: managed.offer.commit, wait: waits })">Try again</button>
                                <button v-else type="button" class="btn primary" :disabled="busy" @click="press('/reel/switch', { commit: managed.offer.commit, wait: waits })">
                                    {{ waits ? 'Switch ' + ends : 'Switch to ' + managed.offer.version }}
                                </button>
                            </p>
                        </template>
                    </template>
                    <template v-else>None</template>
                    <template #means>
                        <template v-if="!managed.offer"><code>make stable</code> in Reel’s own repository looks for a new release and builds it.</template>
                        <template v-else-if="failedOffer && managed.failed">{{ managed.failed.why.charAt(0).toUpperCase() + managed.failed.why.slice(1).replace(/\.$/, '') }}. What it said is in <code>builds/{{ managed.offer.commit }}/start.log</code> in Reel’s data folder.</template>
                        <template v-else-if="managed.offer.missing.length">From main as it was on {{ moment(managed.offer.at) }}. It cannot be switched to: {{ managed.offer.missing.join(', and ') }}. Run <code>make stable</code> again in Reel’s own repository to ask once more.</template>
                        <template v-else>
                            From main as it was on {{ moment(managed.offer.at) }}. Its checks passed on GitHub and on this Mac.
                            <template v-if="managed.phase === 'waiting'"> A run ends the stage it is at, and goes on with the next one by itself after the switch.</template>
                            <template v-else-if="waits && !managed.phase">
                                <b>Not now:</b>{{ ' ' }}
                                <template v-if="reel.inTheWay.length">
                                    <template v-for="(w, i) in reel.inTheWay" :key="w.kind + w.run + w.what + i">
                                        {{ i ? ', ' : '' }}{{ said(w)[0] }}<Link v-if="w.run" :href="'/projects/' + w.project + '/runs/' + w.run">{{ w.task }}</Link>{{ said(w)[1] }}{{ where(w) }} for {{ lasted(w.since) }}</template>.
                                </template>
                                <template v-else>something is under way.</template>
                                Until the switch no new run starts, also not by the autopilot.
                            </template>
                            <template v-else> Your records are copied first, and Reel tries the new build on a copy before it stops this one. This page opens again by itself.</template>
                        </template>
                        <template v-if="managed.offer">
                            <template v-for="n in managed.offer.news" :key="n.version">
                                <p>New in {{ n.version }}:</p>
                                <ReleaseNotes :text="n.text" />
                            </template>
                        </template>
                        <p v-if="managed.unreleased">The newest build of main, <code>{{ short(managed.unreleased.commit) }}</code>, runs in next alone: it is not a release.</p>
                    </template>
                </SettingRow>
                <SettingRow v-if="managed.previous" name="Earlier build">
                    <code>{{ called(managed.previous.commit, managed.versions) }}</code>
                    <p>
                        <button type="button" class="btn" :disabled="busy || !!managed.phase || !!managed.previous.why" @click="press('/reel/back', { wait: waits })">
                            {{ waits && !managed.previous.why ? 'Go back ' + ends : 'Go back to ' + called(managed.previous.commit, managed.versions) }}
                        </button>
                    </p>
                    <template #means>
                        <template v-if="managed.previous.why">{{ managed.previous.why }}</template>
                        <template v-else>The build that ran before this one.</template>
                    </template>
                </SettingRow>
                <StartAtLogin v-if="login" :login="login" :here="here" />
            </tbody>
        </table>
        <table v-else class="set-table">
            <tbody>
                <SettingRow name="Version">
                    <code v-if="reel.build">{{ reel.build.version || reel.build.commit }}</code>
                    <NoData v-else why="This build carries no version information" />
                    <template #means>
                        <template v-if="reel.build">Not a release. Built from the commit <code>{{ reel.build.commit }}</code> of {{ moment(reel.build.at) }}<template v-if="reel.build.changed">, with changes that are in no commit</template>.</template>
                        <template v-else>This build does not say which commit it was made from. One built with <code>make build</code> in Reel’s repository does.</template>
                    </template>
                </SettingRow>
                <SettingRow name="Safe to stop">
                    <Status :said="reel.inTheWay.length ? unsafe : safe" />
                    <p v-for="(w, i) in reel.inTheWay" :key="w.kind + w.run + w.what + i" class="set-under-way">
                        {{ said(w)[0] }}<Link v-if="w.run" :href="'/projects/' + w.project + '/runs/' + w.run">{{ w.task }}</Link>{{ said(w)[1] }}{{ where(w) }} for {{ lasted(w.since) }}.
                    </p>
                    <template #means>
                        <template v-if="!reel.inTheWay.length">Nothing is under way that a stop would cut off.</template>
                        <template v-else-if="runs">A stop now cuts the stage off. It runs again at the next start, or the run waits for you.</template>
                        <template v-else>A stop now breaks off what is under way.</template>
                    </template>
                </SettingRow>
                <SettingRow name="Last copy of the records">
                    <NoData v-if="reel.unread" :why="reel.unread" />
                    <template v-else-if="reel.copy">{{ moment(reel.copy.at) }}, {{ size(reel.copy.size) }}</template>
                    <template v-else>None</template>
                    <template #means>
                        <template v-if="reel.unread">{{ reel.unread }} </template>
                        <template v-else-if="reel.copy">Made before a build changed how the records are kept. The last 20 are in <code>{{ reel.backups }}</code>.</template>
                        <template v-else>Reel makes one before a build changes how the records are kept, and keeps the last 20 in <code>{{ reel.backups }}</code>.</template>
                    </template>
                </SettingRow>
                <StartAtLogin v-if="login" :login="login" :here="here" />
            </tbody>
        </table>
    </section>
</template>
