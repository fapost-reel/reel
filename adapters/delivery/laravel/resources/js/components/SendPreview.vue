<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { ask } from '../actions'
import { useForge } from '../forge'
import type { Preview } from '../types'
import CancelAsk from './CancelAsk.vue'

/** What would go out, word for word, and the person's yes to exactly that. */
const props = defineProps<{ address: string; busy: boolean }>()
const emit = defineEmits<{ send: [digest: string, merge: boolean]; cancel: [data: Record<string, unknown>] }>()

const shown = ref<Preview>()
const failed = ref('')
const loading = ref(false)
const forge = useForge()

// Reel asks git and the forge for it, which takes seconds, so it is a request of its own.
async function load() {
    if (loading.value) return
    loading.value = true
    failed.value = ''
    shown.value = undefined
    try {
        const got = await ask<Preview>(props.address + '/preview')
        if (got.error) failed.value = got.error
        else shown.value = got
    } catch {
        failed.value = 'What would be sent could not be read. Check that Reel runs, then try again.'
    }
    loading.value = false
}
onMounted(load)
</script>

<!-- The title and the body hold the agent's words: interpolated only, never markup. -->
<template>
    <p v-if="loading" class="c2" role="status">Reading what would be sent. This takes a few seconds.</p>
    <p v-if="failed" class="tone-fail" role="alert">{{ failed }}</p>
    <div v-if="shown" class="send-preview">
        <dl class="pairs">
            <template v-if="shown.to !== 'commit'">
                <dt>Repository</dt>
                <dd><code>{{ shown.repository }}</code></dd>
                <dt>Account</dt>
                <dd>{{ shown.account }}</dd>
            </template>
            <dt>Branch</dt>
            <dd><code>{{ shown.branch }}</code></dd>
            <template v-if="shown.title">
                <dt>Into</dt>
                <dd><code>{{ shown.base }}</code></dd>
                <dt>Title</dt>
                <dd class="send-title">{{ shown.title }}</dd>
                <dt>Body</dt>
                <dd><pre class="artifact-text">{{ shown.body }}</pre></dd>
            </template>
            <template v-else>
                <dt>{{ forge.Request }}</dt>
                <dd v-if="shown.to === 'commit'">Nothing is sent. The branch is added to this repository.</dd>
                <dd v-else>None will be opened. The branch is sent to {{ forge.service }}.</dd>
            </template>
            <dt>Files</dt>
            <dd>
                <ul>
                    <li v-for="file in shown.files" :key="file"><code>{{ file }}</code></li>
                </ul>
            </dd>
            <template v-if="shown.leftOut.length">
                <dt>Not sent</dt>
                <dd>
                    <ul>
                        <li v-for="file in shown.leftOut" :key="file"><code>{{ file }}</code></li>
                    </ul>
                </dd>
            </template>
        </dl>
    </div>
    <p v-if="shown?.merges" class="c2">Reel merges it once its checks pass. If the commit changes, or the version is raised, you are asked again.</p>
    <div class="actions stay">
        <button type="button" class="btn primary" :disabled="busy || !shown" @click="emit('send', shown!.digest, !!shown!.merges)">{{ shown?.merges ? 'Send and merge' : 'Send' }}</button>
        <button v-if="failed" type="button" class="btn" :disabled="busy" @click="load">Try again</button>
        <CancelAsk :busy="busy" @cancel="emit('cancel', $event)" />
    </div>
</template>
