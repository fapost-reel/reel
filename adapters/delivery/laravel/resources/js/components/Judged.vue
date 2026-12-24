<script setup lang="ts">
import { Link } from '@inertiajs/vue3'
import { computed } from 'vue'
import type { Run } from '../types'

/** The class the run of a task with none was given and why, and what its work is verified against. */
// address is the runs' own, to which an id is added.
const props = defineProps<{ run: Run; address: string }>()

/** A longer list is folded away, so that the route stays in sight. */
const shown = 5
const who = { agent: 'judged by the agent', person: 'chosen by you', file: "set in the task's file" }

const items = computed(() => props.run.criteria.items)
const from = computed(() => 'from the ' + props.run.criteria.source)
// A run with no class has not got as far as the criteria: only what its brief states is shown.
const criteria = computed(() => !!props.run.class || items.value.length > 0 || !!props.run.criteria.error)
const none = computed(() => {
    const { source } = props.run.criteria
    if (source === 'specification' || source === 'design') return 'The ' + source + ' names no criteria.'
    const writes = (kind: string) => props.run.stages.some((s) => s.writes === kind)
    // A route with both has a stage that specifies; with one of them, that one states the criteria.
    if (writes('specification')) return writes('design') ? 'The specification writes the criteria.' : 'The analysis writes the criteria.'
    if (writes('design')) return 'The design writes the criteria.'
    return 'The brief names no criteria: its goal is what the work is verified against.'
})
</script>

<template>
    <section v-if="run.judged || criteria" class="judged" aria-label="Class and criteria">
        <p v-if="run.judged">
            <b>{{ run.class && run.class !== run.judged.class ? 'At first ' : 'Class ' }}{{ run.judged.class }}:</b>
            {{ run.judged.reason }}
            <span class="c3">· {{ who[run.judged.by] }}</span>{{ ' ' }}
            <Link v-if="run.previous" :href="address + run.previous">The run that judged it</Link>
        </p>
        <template v-if="criteria">
            <p v-if="run.criteria.error" class="tone-fail">{{ run.criteria.error }}</p>
            <p v-else-if="!items.length" class="c2">{{ none }}</p>
            <details v-else-if="items.length > shown">
                <summary>{{ items.length }} criteria <span class="c3">{{ from }}</span></summary>
                <ul><li v-for="(item, i) in items" :key="i">{{ item }}</li></ul>
            </details>
            <template v-else>
                <h2>Criteria <span class="c3">{{ from }}</span></h2>
                <ul><li v-for="(item, i) in items" :key="i">{{ item }}</li></ul>
            </template>
        </template>
    </section>
</template>
