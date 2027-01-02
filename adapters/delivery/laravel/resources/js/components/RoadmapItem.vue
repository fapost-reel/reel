<script setup lang="ts">
import { computed, ref } from 'vue'
import { useForge } from '../forge'
import { link } from '../knowledge'
import { named, offered, why, word, type Item, type Mark, type Spec, type Wait } from '../specs'
import CopyId from './CopyId.vue'
import FileItemForm from './FileItemForm.vue'
import Status from './Status.vue'

/** editable says that an edit of this roadmap may be chosen now; open that the item's form is. */
const props = defineProps<{ spec: Spec; phase: number; item: Item; editable: boolean; mark?: Mark; open: boolean; waits: Wait[]; unnamed: string[] }>()
const emit = defineEmits<{ press: []; add: [Mark]; leave: [] }>()

const forge = useForge()
const because = computed(() => why(props.spec, props.item))
const held = computed(() => props.item.held)
const where = computed(() => (held.value!.number ? forge.value.request + ' ' + forge.value.sigil + held.value!.number : 'branch ' + held.value!.branch))
const task = computed(() => props.item.task || (held.value?.task ?? ''))
const action = computed(() => (props.editable ? offered(props.item) : ''))
const label = computed(() => (props.open ? 'Close' : props.mark ? 'Chosen' : action.value === 'file' ? 'File a task' : action.value ? 'Check it' : ''))
/** The goal stands in two lines until it is pressed. */
const whole = ref(false)
const wave = computed(() => (!props.spec.hasWaves ? '' : props.item.wave < 0 ? 'in no wave' : 'wave ' + props.item.wave))
</script>

<template>
    <li class="item" :class="{ picked: mark || open }">
        <div>
            <b>{{ item.title }}</b>
            <p v-if="task || wave" class="c3"><code v-if="task">{{ task }}</code><CopyId v-if="task" :id="task" :key="task" /><template v-if="task && wave"> · </template>{{ wave }}</p>
            <button v-if="item.goal" type="button" class="goal c2" :class="{ whole }" :aria-expanded="whole" @click="whole = !whole">{{ item.goal }}</button>
        </div>
        <Status :said="word(item)" />
        <p class="why c2">
            <template v-if="held">
                {{ held.action === 'check' ? 'The check is on its way ' + (held.number ? 'with' : 'on') : 'The roadmap names it once' }}
                <a v-if="link(held.url)" :href="link(held.url)" target="_blank" rel="noreferrer">{{ where }}</a><template v-else>{{ where }}</template>{{ held.action === 'check' ? '.' : ' is merged.' }}
            </template>
            <template v-else-if="mark && mark.action === 'file'">Will be filed as <code>{{ named(mark) }}</code>, priority {{ mark.priority }}.</template>
            <template v-else-if="mark && mark.action === 'link'">Will be linked to <code>{{ named(mark) }}</code>.</template>
            <template v-else>{{ because }}</template>
        </p>
        <div class="act">
            <button v-if="label" type="button" class="btn small" :class="{ ghost: open }" :aria-pressed="!!mark && !open" :aria-expanded="action === 'check' || mark?.action === 'check' ? undefined : open" @click="emit('press')">{{ label }}</button>
        </div>
        <FileItemForm v-if="open && (mark || offered(item))" :spec="spec.id" :phase="phase" :item="item" :mark="mark" :waits="waits" :unnamed="unnamed" @add="emit('add', $event)" @leave="emit('leave')" />
    </li>
</template>
