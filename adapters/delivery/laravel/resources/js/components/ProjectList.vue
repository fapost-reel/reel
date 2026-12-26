<script setup lang="ts">
import { Link } from '@inertiajs/vue3'
import { queued, underWay } from '../queue'
import { mark } from '../scripts'
import type { Overview } from '../types'
import Icon from './Icon.vue'
import NoData from './NoData.vue'
import Status from './Status.vue'
import '../../css/projects.css'

/** A card for each project: how much waits for the person, is under way and is in the queue. Which tasks these are is on its own pages. */
defineProps<{ projects: Overview[] }>()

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
                    <p v-for="m in marked(p)" :key="m.run.id" class="project-fault"><Status :said="m.said" /><Link :href="at(p) + '/runs/' + m.run.id">{{ m.run.task }}</Link></p>
                </div>
                <Link class="btn" :href="at(p)" :aria-label="'Open ' + p.name">Open</Link>
            </div>
            <div class="project-numbers">
                <Link v-for="n in numbers(p)" :key="n.name" class="project-number" :class="{ 'needs-you': n.waits, none: !n.count }" :href="n.href">
                    <NoData v-if="n.count === null" /><b v-else>{{ n.count }}</b>
                    <span>{{ n.name }}</span>
                </Link>
            </div>
        </li>
    </ul>
</template>
