<script setup lang="ts">
import { computed, ref, useId } from 'vue'
import { priorities } from '../draft'
import { markOf, type Item, type Mark, type Wait } from '../specs'
import { taskId } from '../taskId'

/**
 * The task of an item of a roadmap: a new one or one that is there. There is no form element and no
 * submit button: Enter must never file anything.
 */
const props = defineProps<{ spec: string; phase: number; item: Item; mark?: Mark; waits: Wait[]; unnamed: string[] }>()
const emit = defineEmits<{ add: [Mark]; leave: [] }>()

const uid = useId()
const at = (name: string) => uid + '-' + name

const there = ref(props.mark?.action === 'link')
const title = ref(props.mark?.action === 'file' ? props.mark.title : props.item.title)
/** The id as typed, "" while it follows the title. */
const written = ref(props.mark?.action === 'file' && props.mark.id !== taskId(props.mark.title) ? props.mark.id : '')
const id = computed(() => written.value || taskId(title.value))
const sentence = (s: string) => (s ? s[0]!.toUpperCase() + s.slice(1) + (/[.!?…]$/.test(s) ? '' : '.') : '')
const goal = ref(props.mark?.action === 'file' ? props.mark.goal : sentence(props.item.goal))
const linked = ref(props.mark?.action === 'link' ? props.mark.linked : '')
const priority = ref(props.mark ? props.mark.priority : 4)

const line = computed(() => `Spec: .ai/specs/${props.spec}/` + (props.phase >= 0 ? ` — Phase ${props.phase}` : ''))
const ready = computed(() => (there.value ? !!linked.value.trim() : !!(title.value.trim() && id.value && goal.value.trim())))

function add() {
    emit(
        'add',
        there.value
            ? markOf('link', props.phase, props.item, { linked: linked.value.trim(), priority: priority.value })
            : markOf('file', props.phase, props.item, { title: title.value, id: id.value, goal: goal.value, priority: priority.value }),
    )
}

const value = (event: Event) => (event.target as HTMLInputElement).value
const cannot = 'so the queue cannot hold this task back for it, and the autopilot may start it too early.'
</script>

<!-- Names and texts of items are interpolated only, never markup. -->
<template>
    <div class="file-form task-form">
        <div class="form-field">
            <span :id="at('task')">Task</span>
            <div class="seg" role="group" :aria-labelledby="at('task')">
                <button type="button" :aria-pressed="!there" @click="there = false">New task</button>
                <button type="button" :aria-pressed="there" @click="there = true">One that is there</button>
            </div>
        </div>

        <template v-if="!there">
            <p v-if="unnamed.length" class="banner quiet">
                <span class="banner-text">Tasks filed for this roadmap that no item names: {{ unnamed.join(', ') }}. Link one instead of filing a second.</span>
            </p>
            <div class="form-field">
                <label :for="at('title')">Title</label>
                <input :id="at('title')" name="title" type="text" class="field" autocomplete="off" :value="title" @input="title = value($event)" />
            </div>
            <div class="form-field">
                <label :for="at('id')">Task id</label>
                <input :id="at('id')" name="id" type="text" class="field mono" autocomplete="off" spellcheck="false" :value="id" @input="written = value($event)" />
            </div>
            <div class="form-field">
                <label :for="at('goal')">What and why</label>
                <textarea :id="at('goal')" name="goal" class="field" rows="5" :value="goal" @input="goal = value($event)"></textarea>
                <p class="c3">Taken from the item. The task also gets the line <code>{{ line }}</code>, so its agents know where it comes from.</p>
            </div>
        </template>
        <template v-else>
            <div v-if="unnamed.length" class="form-field">
                <span :id="at('unnamed')">Filed for this roadmap, named by no item</span>
                <div class="unnamed" role="group" :aria-labelledby="at('unnamed')">
                    <button v-for="u in unnamed" :key="u" type="button" class="btn small mono" :aria-pressed="linked === u" @click="linked = u">{{ u }}</button>
                </div>
            </div>
            <div class="form-field">
                <label :for="at('linked')">Task id</label>
                <input :id="at('linked')" name="linked" type="text" class="field mono" autocomplete="off" spellcheck="false" :value="linked" @input="linked = value($event)" />
                <p class="c3">The task gets the line <code>{{ line }}</code>. Priority and what it waits for count only where Reel puts it into the queue.</p>
            </div>
        </template>

        <div class="form-field">
            <span :id="at('priority')">Priority</span>
            <div class="seg" role="group" aria-label="Priority">
                <button v-for="(meaning, n) in priorities" :key="n" type="button" :aria-pressed="priority === n" :title="meaning" @click="priority = n">{{ n }}</button>
            </div>
            <p class="c3">{{ priority }}: {{ priorities[priority] }}. 0 goes first.</p>
        </div>

        <div v-if="waits.length" class="form-field">
            <span>Waits for, as the roadmap says</span>
            <ul class="waits">
                <li v-for="(w, n) in waits" :key="n" :class="{ loose: w.kind === 'unqueued' || w.kind === 'unfiled' || w.kind === 'unknown' }">
                    <template v-if="w.kind === 'queued'"><b>{{ w.name }}</b>: waits for <code>{{ w.task }}</code>.</template>
                    <template v-else-if="w.kind === 'filed'"><b>{{ w.name }}</b>, filed with it as <code>{{ w.task }}</code>.</template>
                    <template v-else-if="w.kind === 'linked'"><b>{{ w.name }}</b>, linked to <code>{{ w.task }}</code>: the queue holds this task back only while that one waits in it.</template>
                    <template v-else-if="w.kind === 'merged'"><b>{{ w.name }}</b> is merged: nothing to wait for.</template>
                    <template v-else-if="w.kind === 'unfiled'"><b>{{ w.name }}</b> is not filed, {{ cannot }} File that one in the same set.</template>
                    <template v-else-if="w.kind === 'unqueued'"><b>{{ w.name }}</b> is not in the queue, {{ cannot }}</template>
                    <template v-else><b>{{ w.name }}</b> names no one item here, {{ cannot }}</template>
                </li>
            </ul>
        </div>

        <div class="actions">
            <button type="button" class="btn" :disabled="!ready" @click="add">Add to the changes</button>
            <button type="button" class="btn ghost" @click="emit('leave')">Leave it</button>
        </div>
    </div>
</template>
