<script setup lang="ts">
import { Link } from '@inertiajs/vue3'
import { trustBar, trustState } from '../trust'
import type { Project } from '../types'
import Icon from './Icon.vue'

/** Stands over the pages of a project without a yes, says why nothing starts and leads to the answer. */
defineProps<{ project: Project }>()
</script>

<template>
    <div v-if="project.trust === '' || project.trust === 'no'" class="banner waits">
        <Icon name="unknown" class="tone-wait" />
        <span :id="trustBar" class="banner-text">
            <b>{{ trustState(project.trust) }}.</b> Nothing starts in this project before your yes: no run, conversation, autopilot or check.
        </span>
        <Link class="btn" :href="'/projects/' + project.id + '/settings#trust'">{{ project.trust === 'no' ? 'Change the answer' : 'Answer' }}</Link>
    </div>
</template>
