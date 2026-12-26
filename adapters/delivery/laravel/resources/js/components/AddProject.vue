<script setup lang="ts">
import { ref, useId } from 'vue'
import { useAction } from '../actions'
import { useFolderWindow } from '../connect'

/** A folder's path, typed or chosen. */
const emit = defineEmits<{ added: [] }>()

const path = ref('')
const { busy, refusal, post } = useAction()
const field = useId()
const { choosing, failed, choose } = useFolderWindow((chosen) => {
    path.value = chosen
    refusal.value = ''
})

function add() {
    failed.value = ''
    if (path.value.trim()) post('/projects', { path: path.value.trim() }, { onSuccess: () => emit('added') })
}
</script>

<template>
    <form class="add-project" @submit.prevent="add">
        <div class="folder">
            <label class="c3" :for="field">Folder of the repository</label>
            <input :id="field" v-model="path" type="text" class="field" placeholder="~/code/app" autocomplete="off" spellcheck="false" />
            <button type="button" class="btn" :disabled="choosing || busy" @click="choose">{{ choosing ? 'Choosing' : 'Choose…' }}</button>
        </div>
        <p v-if="failed" class="tone-fail" role="alert">{{ failed }}</p>
        <p v-if="refusal" class="tone-fail" role="alert">{{ refusal }}</p>
        <button type="submit" class="btn primary" :disabled="busy || !path.trim()">{{ busy ? 'Adding' : 'Add project' }}</button>
    </form>
</template>
