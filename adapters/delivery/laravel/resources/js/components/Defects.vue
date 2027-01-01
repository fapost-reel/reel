<script setup lang="ts">
import { Link } from '@inertiajs/vue3'
import { ref, watch } from 'vue'
import { moment } from '../format'
import type { DefectTask, Defects } from '../types'

/** What a person says a merged run broke. Nothing waits for it: it is a record for a later look. */
const props = defineProps<{ defects: Defects; project: string; run: string; busy: boolean }>()
const emit = defineEmits<{ mark: [data: Record<string, unknown>]; back: [data: Record<string, unknown>] }>()

const adding = ref(false)
const text = ref('')
/** The mark whose taking back is asked about, by its number. */
const taking = ref(0)

// What was typed stays through a refusal and goes only when a mark of those words has appeared.
const oneLine = (s: string) => s.split(/\s+/).filter(Boolean).join(' ')
watch(
    () => props.defects.marks.map((d) => d.mark),
    (_, before) => {
        if (props.defects.marks.some((d) => !before.includes(d.mark) && d.text === oneLine(text.value))) {
            text.value = ''
            adding.value = false
        }
    },
)

function mark() {
    if (text.value.trim()) emit('mark', { why: text.value.trim() })
}
function back(number: number) {
    taking.value = 0
    emit('back', { mark: number })
}

const address = (d: { mark: number }) => '/projects/' + props.project + '/tasks/new?defect=' + props.run + '&mark=' + d.mark
// A finished run may still wait to be merged, and a task without a run may be in no queue: neither is guessed.
const standing = (t: DefectTask) => (t.merged ? 'merged' : t.open ? 'under way' : t.run ? 'not merged' : 'no run yet')
</script>

<!-- A mark's text is a person's words: interpolated only, never markup. -->
<template>
    <section class="review" aria-label="Defects found after the merge">
        <h2>Defects found after the merge</h2>
        <template v-if="!defects.marks.length">
            <p v-if="defects.takenBack.length"><b>Not marked</b>: no mark stands. What was marked has been taken back and is in the history.</p>
            <p v-else><b>Not marked</b>: nobody has said that this run broke anything.</p>
        </template>
        <div v-for="d in defects.marks" :key="d.mark" class="defect-mark">
            <p class="said">{{ d.text }}</p>
            <p class="c2">Marked {{ moment(d.at) }}</p>
            <p v-if="d.task">
                Filed to mend it:
                <Link v-if="d.task.run" :href="'/projects/' + project + '/runs/' + d.task.run">{{ d.task.task }}</Link>
                <span v-else>{{ d.task.task }}</span>
                <span class="c2"> · {{ standing(d.task) }}</span>
            </p>
            <div class="actions" @keydown.escape="taking = 0">
                <Link v-if="!d.task" class="btn" :href="address(d)">File a task to mend it</Link>
                <Link v-else-if="!d.task.open && !d.task.merged" class="btn" :href="address(d)">File another task</Link>
                <template v-if="taking === d.mark">
                    <span>Take the mark back? It stays in the history.</span>
                    <button type="button" class="btn" :disabled="busy" @click="back(d.mark)">Take it back</button>
                    <button type="button" class="btn ghost" @click="taking = 0">Keep it</button>
                </template>
                <button v-else type="button" class="btn ghost" :disabled="busy" @click="taking = d.mark">Take the mark back</button>
            </div>
        </div>
        <form v-if="adding" class="actions" @submit.prevent="mark" @keydown.escape="adding = false">
            <input v-model="text" type="text" class="field" maxlength="1000" aria-label="What is broken" placeholder="What is broken" />
            <button type="submit" class="btn" :disabled="busy || !text.trim()">Mark</button>
            <button type="button" class="btn ghost" @click="adding = false">Close</button>
        </form>
        <div v-else class="actions">
            <button type="button" class="btn" :disabled="busy" @click="adding = true">Mark a defect</button>
        </div>
    </section>
</template>
