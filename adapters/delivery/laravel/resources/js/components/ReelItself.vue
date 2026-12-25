<script setup lang="ts">
/** "Reel itself" on This Mac: which build runs, what a stop would cut off and the last copy of the records. */
import { Link } from '@inertiajs/vue3'
import { computed } from 'vue'
import { useClock } from '../clock'
import { moment } from '../format'
import type { Reel, UnderWay } from '../settings'
import { execution } from '../status'
import NoData from './NoData.vue'
import SettingRow from './SettingRow.vue'
import Status from './Status.vue'

const props = defineProps<{ reel: Reel; now: string; project: string; going: boolean }>()

const clock = useClock(() => props.now, () => props.going)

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
        case 'dialog': return w.run ? ['A conversation about a step of ', ' is open'] : ['A dialog about a new task is open', '']
        case 'issue': return ['The issue ' + w.what + ' is being read', '']
    }
}

// Another project than the page's is named, and so is the project of a line with no run to open.
const where = (w: UnderWay) => (w.project !== props.project || !w.run ? ' in ' + w.name : '')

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
        <table class="set-table">
            <tbody>
                <SettingRow name="Build">
                    <code v-if="reel.build">{{ reel.build.commit }}</code>
                    <NoData v-else why="This build carries no version information" />
                    <template #means>
                        <template v-if="reel.build">Built from the commit of {{ moment(reel.build.at) }}<template v-if="reel.build.changed">, with changes that are in no commit</template>.</template>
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
                        <template v-else-if="reel.copy">Made before a build changed how the records are kept. The last 5 are in <code>{{ reel.backups }}</code>.</template>
                        <template v-else>Reel makes one before a build changes how the records are kept, and keeps the last 5 in <code>{{ reel.backups }}</code>.</template>
                    </template>
                </SettingRow>
            </tbody>
        </table>
    </section>
</template>
