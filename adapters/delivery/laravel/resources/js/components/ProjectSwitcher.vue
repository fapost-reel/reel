<script setup lang="ts">
import { router } from '@inertiajs/vue3'
import { computed } from 'vue'
import type { Project } from '../types'
import Dropdown from './Dropdown.vue'

/** The project of the page, and under it the list of all. */
const props = defineProps<{ projects: Project[]; current: Project }>()

/** Two projects of one name are told apart by their paths. */
const twin = (p: Project) => props.projects.some((o) => o.id !== p.id && o.name === p.name)
const options = computed(() => props.projects.map((p) => ({ value: p.id, name: p.name, title: p.path, note: twin(p) ? p.path : undefined })))
</script>

<template>
    <Dropdown class="switcher" :model-value="current.id" :options="options" label="Project" :title="current.path" search="Find a project" @change="router.visit('/projects/' + $event)" />
</template>
