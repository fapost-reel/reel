<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, useId } from 'vue'
import { tell, useAction } from '../actions'

/**
 * A folder's path, typed or chosen. The daemon opens the window that chooses it: a browser does not
 * tell a page where a chosen folder is.
 */
const emit = defineEmits<{ added: [] }>()

const path = ref('')
const { busy, refusal, post } = useAction()
const field = useId()
const choosing = ref(false)
const failed = ref('')
// The daemon closes its window when the request goes. A browser may keep a page it left, with its
// requests, for the way back, so leaving ends this one too.
let asking: AbortController | undefined
const leave = () => asking?.abort()
onMounted(() => window.addEventListener('pagehide', leave))
onBeforeUnmount(() => {
    window.removeEventListener('pagehide', leave)
    leave()
})

async function choose() {
    if (choosing.value) return
    choosing.value = true
    failed.value = ''
    const { signal } = (asking = new AbortController())
    try {
        const chosen = await tell<{ path: string; error: string }>('/projects/folder', signal)
        // Kept as it came: the field cannot show a line break of a folder's name, but it is sent.
        if (chosen.path) {
            path.value = chosen.path
            refusal.value = ''
        }
        failed.value = chosen.error
    } catch (error) {
        if (signal.aborted) return
        failed.value = error instanceof TypeError
            ? 'Reel does not answer. Check that it runs, or type the path.'
            : 'The folder window could not be asked for. Reload the page, or type the path.'
    } finally {
        choosing.value = false
    }
}

function add() {
    failed.value = ''
    if (path.value.trim()) post('/projects', { path: path.value.trim() }, { onSuccess: () => emit('added') })
}
</script>

<template>
    <form class="add-project" @submit.prevent="add">
        <div class="folder">
            <label class="c3" :for="field">Folder of the repository</label>
            <!-- Not a type of "text": a password manager takes a form with one such field for a sign-in, whatever autocomplete says. -->
            <input :id="field" v-model="path" type="search" role="textbox" name="folder" class="field" placeholder="~/code/app" autocomplete="off" spellcheck="false" />
            <button type="button" class="btn" :disabled="choosing || busy" @click="choose">{{ choosing ? 'Choosing' : 'Choose…' }}</button>
        </div>
        <p v-if="failed" class="tone-fail" role="alert">{{ failed }}</p>
        <p v-if="refusal" class="tone-fail" role="alert">{{ refusal }}</p>
        <button type="submit" class="btn primary" :disabled="busy || !path.trim()">{{ busy ? 'Adding' : 'Add project' }}</button>
    </form>
</template>
