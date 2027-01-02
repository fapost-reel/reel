<script setup lang="ts">
import { Link } from '@inertiajs/vue3'
import { computed, ref } from 'vue'
import { useAction } from '../actions'
import { queued, underWay } from '../queue'
import { mark } from '../scripts'
import type { Overview } from '../types'
import CopyId from './CopyId.vue'
import Icon from './Icon.vue'
import NoData from './NoData.vue'
import Status from './Status.vue'
import Window from './Window.vue'
import '../../css/projects.css'

/** A card for each project: how much waits for the person, is under way and is in the queue. Which tasks these are is on its own pages. */
const props = defineProps<{ projects: Overview[] }>()

const at = (p: Overview) => '/projects/' + p.id
/** null where a part of the number cannot be read. */
const working = (p: Overview) => (p.error || p.unread ? null : p.going.length + underWay(p.queue).filter((i) => !i.run).length)
const numbers = (p: Overview) => [
    { name: p.waiting === 1 ? 'waits for you' : 'wait for you', count: p.error ? null : p.waiting, href: at(p), waits: p.waiting > 0 },
    { name: 'under way', count: working(p), href: at(p), waits: false },
    { name: 'in the queue', count: p.unread ? null : queued(p.queue).length, href: at(p) + '/queue', waits: false },
]
/** Runs whose script wants the person: no number tells of them. */
const marked = (p: Overview) => p.going.flatMap((run) => { const said = mark(run.script); return said ? [{ run, said }] : [] })

/** The project the person is asked about; it is said in the window why it cannot be taken out. */
const leaving = ref('')
const left = computed(() => props.projects.find((p) => p.id === leaving.value))
const { busy, refusal, post } = useAction()
function ask(id: string) {
    refusal.value = ''
    leaving.value = id
}
const disconnect = () => post(at(left.value!) + '/disconnect', {}, { onSuccess: () => (leaving.value = '') })
</script>

<template>
    <ul class="projects">
        <li v-for="p in projects" :key="p.id" class="project" :class="{ 'needs-you': p.waiting }">
            <div class="project-head">
                <div>
                    <h2>{{ p.name }}</h2>
                    <p class="c3">{{ p.path }}</p>
                    <Status v-if="p.suspended" :said="{ icon: 'failed', label: 'Autopilot is suspended', tone: 'fail' }" />
                    <template v-for="why in [p.error, p.unread]" :key="why">
                        <p v-if="why" class="project-fault"><Icon name="failed" class="tone-fail" /><span>{{ why }}</span></p>
                    </template>
                    <p v-for="m in marked(p)" :key="m.run.id" class="project-fault"><Status :said="m.said" /><Link :href="at(p) + '/runs/' + m.run.id">{{ m.run.task }}</Link><CopyId :id="m.run.task" /></p>
                </div>
                <div class="project-acts">
                    <Link class="btn" :href="at(p)" :aria-label="'Open ' + p.name">Open</Link>
                    <button type="button" class="btn ghost" :aria-label="'Disconnect ' + p.name" title="Disconnect" aria-haspopup="dialog" @click="ask(p.id)"><Icon name="unplug" /></button>
                </div>
            </div>
            <div class="project-numbers">
                <Link v-for="n in numbers(p)" :key="n.name" class="project-number" :class="{ 'needs-you': n.waits, none: !n.count }" :href="n.href">
                    <NoData v-if="n.count === null" /><b v-else>{{ n.count }}</b>
                    <span>{{ n.name }}</span>
                </Link>
            </div>
        </li>
    </ul>
    <Window v-if="left" :title="'Disconnect ' + left.name + '?'" shade @close="leaving = ''">
        <p>Reel leaves the project alone: it starts no run in it and watches none of its pull requests. The folder and its files stay as they are.</p>
        <p class="c2">Connect the same folder again, and its tasks and runs are back. The autopilot is then off, Reel asks again whether you trust the project, and a board you allowed needs your yes again.</p>
        <p v-if="refusal" class="tone-fail" role="alert">{{ refusal }}</p>
        <div class="actions">
            <button type="button" class="btn danger" :disabled="busy" @click="disconnect">{{ busy ? 'Disconnecting' : 'Disconnect' }}</button>
            <button type="button" class="btn ghost" @click="leaving = ''">Cancel</button>
        </div>
    </Window>
</template>
