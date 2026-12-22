<script setup lang="ts">
import { router } from '@inertiajs/vue3'
import { ref } from 'vue'
import type { Project } from '../types'
import AddProject from './AddProject.vue'
import Window from './Window.vue'

defineProps<{ projects: Project[]; current: Project }>()
const adding = ref(false)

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
    <button type="button" class="btn ghost small" @click="adding = true">Add project</button>
    <Window v-if="adding" title="Add project" @close="adding = false">
        <AddProject @added="adding = false" />
    </Window>
</template>
