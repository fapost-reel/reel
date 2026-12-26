<script setup lang="ts">
import { Link } from '@inertiajs/vue3'
import { words } from '../format'
import type { Frame } from '../types'
import ProjectSwitcher from './ProjectSwitcher.vue'
import RunList from './RunList.vue'
import RunTask from './RunTask.vue'

/** The list beside the page: the runs of a project and what was decided without the person. */
defineProps<{ frame: Frame; current?: string; task?: string }>()
defineEmits<{ close: [] }>()
</script>

<template>
    <div class="side">
        <div class="side-head">
            <ProjectSwitcher :projects="frame.projects" :current="frame.project" />
            <!-- Only where the list lies over the page. -->
            <button type="button" class="btn ghost small list-close" @click="$emit('close')">Close</button>
        </div>
        <div class="side-actions">
            <RunTask :key="frame.project.id" :project="frame.project" />
            <Link class="btn" :href="'/projects/' + frame.project.id + '/tasks/new'">New task</Link>
        </div>
        <RunList :project="frame.project" :runs="frame.runs" :current="current" :task="task" :now="frame.now" />
        <section class="decided" aria-label="Decided without you">
            <h2>
                <Link :href="'/projects/' + frame.project.id + '/decisions'">
                    Decided without you <span class="c3">{{ frame.decidedCount }}</span>
                </Link>
            </h2>
            <ul>
                <li v-for="d in frame.decided" :key="d.seq">
                    <span class="c2">{{ d.question || words(d.kind) }}</span>
                    <span>{{ d.choice }} in <Link :href="'/projects/' + frame.project.id + '/runs/' + d.run">{{ d.task }}</Link></span>
                </li>
            </ul>
        </section>
    </div>
</template>
