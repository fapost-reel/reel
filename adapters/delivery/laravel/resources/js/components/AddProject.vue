<script setup lang="ts">
import { ref } from 'vue'
import { useAction } from '../actions'

/** A folder's path, typed or pasted: a browser does not tell a page where a chosen folder is. */
const emit = defineEmits<{ added: [] }>()

const path = ref('')
const { busy, refusal, post } = useAction()

function add() {
    if (path.value.trim()) post('/projects', { path: path.value.trim() }, { onSuccess: () => emit('added') })
}
</script>

<template>
    <form class="add-project" @submit.prevent="add">
        <label>
            <span class="c3">Folder of the repository</span>
            <input v-model="path" type="text" class="field" placeholder="~/code/app" autocomplete="off" spellcheck="false" />
        </label>
        <p v-if="refusal" class="tone-fail" role="alert">{{ refusal }}</p>
        <button type="submit" class="btn primary" :disabled="busy || !path.trim()">{{ busy ? 'Adding' : 'Add project' }}</button>
    </form>
</template>
