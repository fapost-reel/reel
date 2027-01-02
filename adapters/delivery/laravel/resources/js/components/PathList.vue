<script setup lang="ts">
import { withPath } from '../teamForm'

/** The paths of one key of the team's file: what is listed, what is typed and not added, and what was found to add. */
defineProps<{ id: string; placeholder: string; found?: string[]; disabled?: boolean; invalid?: boolean; describedby?: string }>()
const paths = defineModel<string[]>({ required: true })
const typed = defineModel<string>('typed', { default: '' })

function add(path: string) {
    paths.value = withPath(paths.value, path)
}
function addTyped() {
    add(typed.value)
    typed.value = ''
}
</script>

<template>
    <ul v-if="paths.length" class="set-paths">
        <li v-for="path in paths" :key="path">
            <code>{{ path }}</code>
            <button type="button" class="btn ghost small" :aria-label="'Remove ' + path" :disabled="disabled" @click="paths = paths.filter((p) => p !== path)">Remove</button>
        </li>
    </ul>
    <p v-else class="c3">nothing</p>
    <span class="set-add">
        <input
            :id="id"
            v-model="typed"
            type="text"
            class="field mono"
            :placeholder="placeholder"
            autocomplete="off"
            spellcheck="false"
            :disabled="disabled"
            :aria-invalid="!!invalid"
            :aria-describedby="describedby"
            @keydown.enter.prevent="addTyped"
        />
        <button type="button" class="btn" :disabled="disabled || !typed.trim()" @click="addTyped">Add</button>
    </span>
    <span v-if="found?.length" class="set-found">
        <button v-for="path in found" :key="path" type="button" class="btn small" :disabled="disabled" @click="add(path)">Add {{ path }}</button>
    </span>
</template>
