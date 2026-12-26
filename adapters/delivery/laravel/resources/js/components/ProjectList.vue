<script setup lang="ts">
import { Link } from '@inertiajs/vue3'
import { computed } from 'vue'
import { age, words } from '../format'
import { proposed } from '../proposal'
import { queued, underWay } from '../queue'
import { mark } from '../scripts'
import { runExecution } from '../status'
import type { Overview, RunEntry, Wait } from '../types'
import CopyId from './CopyId.vue'
import Icon from './Icon.vue'
import Status from './Status.vue'
import '../../css/projects.css'

/**
 * What waits for the person in every project, then a row for each project. It says where something waits
 * and leads there; what is asked, and the buttons, are on that page.
 */
const props = defineProps<{ projects: Overview[]; waits: Wait[]; now: string }>()

const at = (project: string) => '/projects/' + project
/** The page that takes the decision: a run's own where "Waiting for you" would only lead on to it. */
function place(w: Wait) {
    if (w.proposal) return at(w.project) + '/waiting#proposal-' + w.proposal.id
    if (w.kind === 'gate' || w.kind === 'stop') return at(w.project) + '/runs/' + w.run
    return at(w.project) + '/waiting#waits-' + w.run
}
function what(w: Wait) {
    if (w.proposal) return 'proposed by an agent'
    const need = w.kind === 'gate' ? 'design to approve' : w.kind === 'merge' ? 'merge' : words(w.need)
    return need + (w.stage ? ' · ' + w.stage : '')
}
const key = (w: Wait) => [w.project, w.kind, w.run, w.proposal?.id].join()

const goingShown = 5
/**
 * What of a project's work has a line of its own: always a script that wants the person, then what is not
 * done, and last what only its pull request keeps open.
 */
function shown(going: RunEntry[]) {
    const marked = going.filter((r) => mark(r.script))
    const plain = going.filter((r) => !mark(r.script))
    const rest = [...plain.filter((r) => r.status !== 'completed'), ...plain.filter((r) => r.status === 'completed')]
    return [...marked, ...rest.slice(0, Math.max(goingShown - marked.length, 0))]
}
const inJig = (p: Overview) => underWay(p.queue).filter((i) => !i.run).length
const unknown = computed(() => props.projects.some((p) => p.error))
</script>

<template>
    <section aria-labelledby="all-waits">
        <h2 id="all-waits" class="queue-head">Waiting for you <span class="c3">{{ waits.length }}</span></h2>
        <ul v-if="waits.length">
            <li v-for="w in waits" :key="key(w)" class="all-wait">
                <Icon name="waiting" class="tone-wait" />
                <span class="all-of c2">{{ w.name }}</span>
                <span class="all-task">
                    <Link class="all-link" :href="place(w)">{{ w.proposal ? proposed(w.proposal) : w.task }}</Link>
                    <CopyId v-if="w.task" :id="w.task" />
                </span>
                <span class="all-what c2">{{ what(w) }}</span>
                <span class="all-age c3">{{ age(w.at, Date.parse(now)) }}</span>
            </li>
        </ul>
        <p v-else class="all-none c2">Nothing waits for you{{ unknown ? ' in the projects that can be read' : '' }}.</p>
    </section>

    <section aria-labelledby="all-projects">
        <h2 id="all-projects" class="queue-head">Projects <span class="c3">{{ projects.length }}</span></h2>
        <ul>
            <li v-for="p in projects" :key="p.id" class="all-project">
                <div>
                    <Link class="all-link" :href="at(p.id)">{{ p.name }}</Link>
                    <p class="c3">{{ p.path }}</p>
                    <Status v-if="p.suspended" :said="{ icon: 'failed', label: 'Autopilot is suspended', tone: 'fail' }" />
                </div>
                <p v-if="p.error" class="all-going all-unread"><Icon name="failed" class="tone-fail" /><span>{{ p.error }}</span></p>
                <ul v-else class="all-going">
                    <li v-for="r in shown(p.going)" :key="r.id">
                        <Status :said="runExecution(r.status, r.need)" wordless />
                        <Link :href="at(p.id) + '/runs/' + r.id">{{ r.task }}</Link>
                        <CopyId :id="r.task" />
                        <Status v-if="mark(r.script)" :said="mark(r.script)!" />
                    </li>
                    <li v-if="p.going.length > shown(p.going).length">
                        <Link :href="at(p.id)">and {{ p.going.length - shown(p.going).length }} more</Link>
                    </li>
                    <li v-if="inJig(p)" class="c2">{{ inJig(p) }} under way in Jig</li>
                    <li v-if="!p.going.length && !inJig(p) && !p.unread" class="c3">Nothing under way</li>
                </ul>
                <p v-if="p.unread" class="all-queue all-unread"><Icon name="failed" class="tone-fail" /><span>{{ p.unread }}</span></p>
                <div v-else class="all-queue">
                    <Link v-if="queued(p.queue).length" :href="at(p.id) + '/queue'">{{ queued(p.queue).length }} in the queue</Link>
                    <span v-else class="c3">Nothing in the queue</span>
                    <p v-if="p.next" class="c2">Next: {{ p.next }}</p>
                </div>
                <Link v-if="p.waiting" class="all-waiting" :href="at(p.id) + '/waiting'">{{ p.waiting === 1 ? '1 waits' : p.waiting + ' wait' }} for you</Link>
            </li>
        </ul>
    </section>
</template>
