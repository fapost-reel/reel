<script setup lang="ts">
import { router } from '@inertiajs/vue3'
import type { Project } from '../types'

defineProps<{ projects: Project[]; current: Project }>()

function go(event: Event) {
    router.visit('/projects/' + (event.target as HTMLSelectElement).value)
}
</script>

<template>
    <label class="switcher">
        <span class="sr">Project</span>
        <select :value="current.id" :title="current.path" @change="go">
            <option v-for="project in projects" :key="project.id" :value="project.id">{{ project.name }}</option>
        </select>
    </label>
</template>
