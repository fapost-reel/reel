<script setup lang="ts" generic="T extends string">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, useId, watch } from 'vue'
import type { Choice } from '../choice'
import Icon from './Icon.vue'

/**
 * One of several, in place of the browser's own list, which has a look of its own on every machine.
 * `compact` is a button of the chosen icon alone, with the label beside it as in the rail. With `search`, the words of the field, it is found by a part of its name or of its title.
 */
const props = defineProps<{ options: Choice<T>[]; id?: string; label?: string; title?: string; placeholder?: string; search?: string; compact?: boolean; disabled?: boolean }>()
const model = defineModel<T>({ required: true })
/** After the model has the new value, and only for a new one. */
const emit = defineEmits<{ change: [value: T] }>()

const own = useId()
const open = ref(false)
/** Over the button, where there is no room under it. */
const up = ref(false)
/** How high its rows may be without leaving the window, in pixels. */
const room = ref(360)
const sought = ref('')
/** The row the arrows stand on, which Enter chooses. */
const at = ref(0)
const box = ref<HTMLElement>()
const opener = ref<HTMLButtonElement>()
const field = ref<HTMLInputElement>()

const chosen = computed(() => props.options.find((o) => o.value === model.value))
const found = computed(() => {
    const parts = sought.value.toLowerCase().split(/\s+/).filter(Boolean)
    const has = (text = '') => parts.every((part) => text.toLowerCase().includes(part))
    // A name says more than the title behind it.
    return [...props.options.filter((o) => has(o.name)), ...props.options.filter((o) => !has(o.name) && has(o.title))]
})
const active = computed(() => (open.value && found.value.length ? own + '-' + at.value : undefined))

watch(sought, () => (at.value = 0))
watch(at, async () => {
    await nextTick()
    box.value?.querySelector('.dropdown-row.at')?.scrollIntoView?.({ block: 'nearest' })
})
watch(() => props.disabled, (now) => now && (open.value = false))

async function show() {
    sought.value = ''
    at.value = Math.max(0, props.options.findIndex((o) => o.value === model.value))
    const place = opener.value!.getBoundingClientRect()
    const needs = Math.min(props.options.length * 36 + (props.search ? 60 : 24), 420)
    up.value = window.innerHeight - place.bottom < needs && place.top > window.innerHeight - place.bottom
    // The header stands over the page; around the rows are the paddings and the field.
    room.value = Math.max(120, (up.value ? place.top - 56 : window.innerHeight - place.bottom - 12) - (props.search ? 60 : 24))
    open.value = true
    await nextTick()
    // In sight without scrolling to it, for the page would move under the pointer.
    field.value?.focus({ preventScroll: true })
    box.value?.querySelector('.dropdown-row.at')?.scrollIntoView?.({ block: 'nearest' })
}
function hide() {
    open.value = false
    opener.value?.focus()
}
function choose(option?: Choice<T>) {
    if (!option) return
    hide()
    if (option.value === model.value) return
    model.value = option.value
    emit('change', option.value)
}

/** Letters typed on the button go to the row that begins with them, as in the browser's list. */
let typed = ''
let pause: ReturnType<typeof setTimeout> | undefined
function type(letter: string) {
    clearTimeout(pause)
    pause = setTimeout(() => (typed = ''), 600)
    typed += letter.toLowerCase()
    const row = found.value.findIndex((o) => o.name.toLowerCase().startsWith(typed))
    if (row >= 0) at.value = row
}

function key(event: KeyboardEvent) {
    if (event.isComposing || event.metaKey || event.ctrlKey || event.altKey) return
    const { key } = event
    const inField = event.target === field.value
    const letter = key.length === 1 && key !== ' '
    if (!open.value) {
        // Enter and the space bar press the button themselves.
        if (key !== 'ArrowDown' && key !== 'ArrowUp' && !letter) return
        void show()
        if (letter && !props.search) type(key)
    } else {
        const last = found.value.length - 1
        if (key === 'ArrowDown') at.value = at.value < last ? at.value + 1 : 0
        else if (key === 'ArrowUp') at.value = at.value > 0 ? at.value - 1 : Math.max(0, last)
        else if (key === 'Home' && !inField) at.value = 0
        else if (key === 'End' && !inField) at.value = Math.max(0, last)
        else if (key === 'Enter' || (key === ' ' && !inField)) choose(found.value[at.value])
        else if (key === 'Tab') return void (open.value = false)
        // This list alone closes, not what it stands in.
        else if (key === 'Escape') event.stopPropagation(), hide()
        else if (letter && !inField) type(key)
        else return
    }
    event.preventDefault()
}

function press(event: Event) {
    if (open.value && !box.value?.contains(event.target as Element)) open.value = false
}
onMounted(() => document.addEventListener('pointerdown', press))
onBeforeUnmount(() => {
    document.removeEventListener('pointerdown', press)
    clearTimeout(pause)
})
</script>

<template>
    <div ref="box" class="dropdown" :class="{ compact, open }" @keydown="key">
        <button
            :id="id"
            ref="opener"
            type="button"
            class="dropdown-button"
            :class="{ unset: !chosen }"
            role="combobox"
            aria-haspopup="listbox"
            :aria-expanded="open"
            :aria-controls="open ? own : undefined"
            :aria-activedescendant="search ? undefined : active"
            :aria-label="label"
            :title="title"
            :disabled="disabled"
            @click="open ? hide() : show()"
        >
            <template v-if="compact"><Icon v-if="chosen?.icon" :name="chosen.icon" /><span class="sr">{{ chosen?.name }}</span><span class="rail-name" aria-hidden="true">{{ label }}</span></template>
            <template v-else><span>{{ chosen?.name ?? placeholder ?? model }}</span><Icon name="chevron" /></template>
        </button>
        <div v-if="open" class="dropdown-list" :class="{ up }" :style="{ '--room': room + 'px' }">
            <!-- Of this type, for a password manager offers itself to a field of text. -->
            <input
                v-if="search"
                ref="field"
                v-model="sought"
                type="search"
                role="combobox"
                name="search"
                class="field"
                :placeholder="search"
                :aria-label="search"
                aria-expanded="true"
                aria-autocomplete="list"
                :aria-controls="own"
                :aria-activedescendant="active"
                autocomplete="off"
                spellcheck="false"
            />
            <ul v-show="found.length" :id="own" role="listbox" :aria-label="label">
                <li
                    v-for="(o, i) in found"
                    :id="own + '-' + i"
                    :key="o.value"
                    role="option"
                    class="dropdown-row"
                    :class="{ at: i === at, chosen: o.value === model }"
                    :aria-selected="o.value === model"
                    :title="o.title"
                    @pointermove="at = i"
                    @mousedown.prevent
                    @click="choose(o)"
                >
                    <Icon v-if="o.icon" :name="o.icon" />
                    <span>{{ o.name }}<small v-if="o.note" class="c3">{{ o.note }}</small></span>
                    <Icon v-if="o.value === model" name="check" class="dropdown-check" />
                </li>
            </ul>
            <p v-if="!found.length" class="c3 dropdown-none" role="status">Nothing of this name.</p>
        </div>
    </div>
</template>
