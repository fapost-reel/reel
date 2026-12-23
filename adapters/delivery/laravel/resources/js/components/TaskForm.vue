<script setup lang="ts">
import { computed, nextTick, ref, useId } from 'vue'
import { classes, depths, hotfixRefused, priorities, type Draft } from '../draft'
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
function pick(name: 'class' | 'depth' | 'priority', value: string | number) {
    Object.assign(props.draft, { [name]: value })
    emit('edited', name)
}

const list = ref<HTMLElement>()
async function focus(line: number) {
    await nextTick()
    list.value?.querySelectorAll('input')[line]?.focus()
}
function line(index: number, value: string) {
    props.draft.criteria[index] = value
    emit('edited', 'criteria')
}
function add(after: number) {
    props.draft.criteria.splice(after + 1, 0, '')
    emit('edited', 'criteria')
    focus(after + 1)
}
function enter(event: KeyboardEvent, index: number) {
    // Enter that ends a word being composed is not for the page.
    if (event.isComposing) return
    event.preventDefault()
    add(index)
}
function remove(index: number) {
    props.draft.criteria.splice(index, 1)
    if (!props.draft.criteria.length) props.draft.criteria.push('')
    emit('edited', 'criteria')
    focus(Math.min(index, props.draft.criteria.length - 1))
}

const hotfix = computed(() => props.draft.depth === 'hotfix')
// A hotfix goes first whatever the person had chosen, which comes back with another route.
const priority = computed(() => (hotfix.value ? 0 : props.draft.priority))
const refused = computed(() => props.errors.depth || hotfixRefused(props.draft))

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
            <textarea :id="at('goal')" name="goal" class="field" rows="5" v-bind="marks('goal')" :value="draft.goal" @input="write('goal', value($event))"></textarea>
            <p v-if="errors.goal" :id="at('goal-error')" class="field-error">{{ errors.goal }}</p>
        </div>

        <div class="form-field" role="group" :aria-labelledby="at('criteria')">
            <span :id="at('criteria')">Acceptance criteria</span>
            <ol ref="list" class="criteria">
                <li v-for="(criterion, i) in draft.criteria" :key="i">
                    <span class="c3" aria-hidden="true">{{ i + 1 }}</span>
                    <label class="sr" :for="at('criterion-' + i)">Criterion {{ i + 1 }}</label>
                    <input :id="at('criterion-' + i)" name="criterion" type="text" class="field" autocomplete="off" v-bind="marks('criteria')" :value="criterion" @input="line(i, value($event))" @keydown.enter="enter($event, i)" />
                    <button type="button" class="btn ghost" :aria-label="'Remove criterion ' + (i + 1)" :disabled="draft.criteria.length === 1 && !criterion" @click="remove(i)">Remove</button>
                </li>
            </ol>
            <button type="button" class="btn ghost add-criterion" @click="add(draft.criteria.length - 1)">Add a criterion</button>
            <p v-if="errors.criteria" :id="at('criteria-error')" class="field-error">{{ errors.criteria }}</p>
        </div>

        <div class="form-field" data-field="class">
            <span :id="at('class')">Risk class</span>
            <div class="seg" role="group" :aria-labelledby="at('class')" v-bind="marks('class', true)">
                <button v-for="c in classes" :key="c" type="button" :aria-pressed="draft.class === c" @click="pick('class', c)">{{ c }}</button>
            </div>
            <p :id="at('class-hint')" class="c3">A stage may ask to raise it, or to lower it with a reason.</p>
            <p v-if="errors.class" :id="at('class-error')" class="field-error">{{ errors.class }}</p>
        </div>

        <div class="form-field" data-field="depth">
            <span :id="at('depth')">Route</span>
            <div class="seg" role="group" :aria-labelledby="at('depth')" :aria-invalid="refused ? 'true' : undefined" :aria-describedby="refused ? at('depth-error') : undefined">
                <button v-for="d in depths" :key="d.value" type="button" :aria-pressed="draft.depth === d.value" @click="pick('depth', d.value)">{{ d.name }}</button>
            </div>
            <p v-if="!draft.depth && mySetting" class="c3">My setting is {{ mySetting }} for this project now.</p>
            <p v-if="refused" :id="at('depth-error')" class="field-error">{{ refused }}</p>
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
