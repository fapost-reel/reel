<script setup lang="ts">
import { computed, ref, useId } from 'vue'
import { depths, priorities, type Draft } from '../draft'
import { taskId } from '../taskId'

/**
 * The fields of a new task, written into the draft it is given. There is no form element and no
 * submit button: Enter must never create or start anything, which spends tokens.
 */
const props = defineProps<{ draft: Draft; errors: Record<string, string>; mySetting?: string }>()
const emit = defineEmits<{ edited: [field: string] }>()

const uid = useId()
const at = (name: string) => uid + '-' + name
// What an assistive reader is told about a field: its error, then its hint.
function marks(name: string, hint = false) {
    const told = [props.errors[name] ? at(name + '-error') : '', hint ? at(name + '-hint') : ''].filter(Boolean)
    return { 'aria-invalid': props.errors[name] ? ('true' as const) : undefined, 'aria-describedby': told.join(' ') || undefined }
}

/** The id was emptied and is still being typed: the suggestion waits until the field is left. */
const emptied = ref(false)
const id = computed(() => props.draft.id || (emptied.value ? '' : taskId(props.draft.title)))

function write(name: 'title' | 'id' | 'goal', value: string) {
    // The id follows the title, so what was said about the old one no longer holds.
    if (name === 'title' && !props.draft.id) emit('edited', 'id')
    if (name === 'id') emptied.value = !value
    props.draft[name] = value
    emit('edited', name)
}
function pick(name: 'depth' | 'priority', value: string | number) {
    Object.assign(props.draft, { [name]: value })
    emit('edited', name)
}

const hotfix = computed(() => props.draft.depth === 'hotfix')
// A hotfix goes first whatever the person had chosen, which comes back with another route.
const priority = computed(() => (hotfix.value ? 0 : props.draft.priority))

// A long line wraps, at about 80 characters in the width of the form.
const rows = computed(() => Math.min(24, Math.max(5, props.draft.goal.split('\n').reduce((sum, line) => sum + Math.max(1, Math.ceil(line.length / 80)), 0))))

const value = (event: Event) => (event.target as HTMLInputElement).value
</script>

<template>
    <div class="task-form">
        <div class="form-field">
            <label :for="at('title')">Title</label>
            <input :id="at('title')" name="title" type="text" class="field" autocomplete="off" v-bind="marks('title')" :value="draft.title" @input="write('title', value($event))" />
            <p v-if="errors.title" :id="at('title-error')" class="field-error">{{ errors.title }}</p>
        </div>

        <div class="form-field">
            <label :for="at('id')">Task id</label>
            <input :id="at('id')" name="id" type="text" class="field mono" autocomplete="off" spellcheck="false" v-bind="marks('id')" :value="id" @input="write('id', value($event))" @blur="emptied = false" />
            <p v-if="errors.id" :id="at('id-error')" class="field-error">{{ errors.id }}</p>
        </div>

        <div class="form-field">
            <label :for="at('goal')">What and why</label>
            <textarea :id="at('goal')" name="goal" class="field" :rows="rows" v-bind="marks('goal', true)" :value="draft.goal" @input="write('goal', value($event))"></textarea>
            <p :id="at('goal-hint')" class="c3">Acceptance criteria may be written here: the agent takes them as they stand. It judges the risk class and writes the rest.</p>
            <p v-if="errors.goal" :id="at('goal-error')" class="field-error">{{ errors.goal }}</p>
        </div>

        <div class="form-field" data-field="depth">
            <span :id="at('depth')">Route</span>
            <div class="seg" role="group" :aria-labelledby="at('depth')" v-bind="marks('depth')">
                <button v-for="d in depths" :key="d.value" type="button" :aria-pressed="draft.depth === d.value" @click="pick('depth', d.value)">{{ d.name }}</button>
            </div>
            <p v-if="!draft.depth && mySetting" class="c3">My setting is {{ mySetting }} for this project now.</p>
            <p v-if="errors.depth" :id="at('depth-error')" class="field-error">{{ errors.depth }}</p>
        </div>

        <div class="form-field" data-field="priority">
            <span :id="at('priority')">Priority</span>
            <div class="seg" role="group" :aria-labelledby="at('priority')" v-bind="marks('priority', true)">
                <button v-for="(meaning, n) in priorities" :key="n" type="button" :aria-pressed="priority === n" :disabled="hotfix" :title="meaning" @click="pick('priority', n)">{{ n }}</button>
            </div>
            <p :id="at('priority-hint')" class="c3">
                <template v-if="hotfix">A hotfix goes first, at priority 0. It drops the plan and the review and needs one test of the bug.</template>
                <template v-else>{{ draft.priority }}: {{ priorities[draft.priority] }}. 0 goes first; the priority counts in the queue.</template>
            </p>
            <p v-if="errors.priority" :id="at('priority-error')" class="field-error">{{ errors.priority }}</p>
        </div>
    </div>
</template>
