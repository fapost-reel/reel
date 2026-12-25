<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { ask, useAction } from '../actions'
import { moment } from '../format'
import type { Place } from '../place'

/** Where the project's checks run: what Reel found, what code of a task can do there, and the person's choice. */
const props = defineProps<{ address: string }>()

const place = ref<Place | null>(null)
const unread = ref('')
async function read() {
    try {
        const answer = await ask<Place>(props.address + '/settings/place')
        // An answer of another shape is one that could not be read.
        if (!Array.isArray(answer?.tampered)) throw new Error('not a place')
        place.value = answer
        unread.value = ''
    } catch {
        unread.value = 'Where the checks run could not be read. Reload the page to try again.'
    }
}
onMounted(read)

const { busy, refusal, post } = useAction()
const after = { onFinish: read }
// The yes names what was shown: another container by now is refused, and shown.
const allow = () => post(props.address + '/settings/place/allow', { digest: place.value!.container!.digest }, after)
const choose = (value: '' | 'mac') => post(props.address + '/settings/place', { value }, after)
const looked = () => post(props.address + '/settings/place/looked', {}, after)

const box = computed(() => place.value?.container ?? null)
const allowed = computed(() => place.value?.choice === 'container' && !place.value.changed && !place.value.closed)
const ssh = computed(() => box.value?.mounts.find((m) => /(^|\/)\.ssh(\/|$)/.test(m.source))?.source)
const allows = computed(() => {
    const c = box.value
    return !!c && !place.value?.closed && place.value?.found === 'container' && !allowed.value && c.running && !c.socket
})
</script>

<template>
    <section class="place" aria-labelledby="check-place">
        <h2 id="check-place">Where the checks run</h2>
        <p v-if="unread" class="tone-fail" role="alert">{{ unread }}</p>
        <p v-if="!place && !unread" class="c2" role="status">Looking for a container</p>
        <template v-if="place">
            <template v-if="place.tampered.length">
                <p class="tone-fail" role="alert">
                    <b>Files that git runs or Reel reads changed while a check ran in the container.</b> The check may have changed them, or you or another program. Reel starts no git in this project until you have looked at them.
                </p>
                <ul class="place-files">
                    <li v-for="file in place.tampered" :key="file"><code>{{ file }}</code></li>
                </ul>
                <p class="c2">
                    Names that begin with <code>&lt;tree&gt;</code> are of the tree of the run, the others of the project's folder. Look before
                    you run git there yourself.
                </p>
                <button type="button" class="btn primary" :disabled="busy" @click="looked">I have looked</button>
            </template>
            <p v-if="place.error" class="tone-fail" role="alert">{{ place.error }}</p>

            <p v-if="place.choice === 'mac'">On this Mac.</p>
            <p v-else-if="place.signs">
                <b>No checks run yet.</b> This project lives in a container that Reel cannot run checks in yet: {{ place.signs }}.
            </p>
            <p v-else-if="place.found === 'silent'">
                <b>Docker does not answer.</b> Start Docker and reload the page<template v-if="place.choice === 'container' || place.known">: no check of this project runs until then</template>.
            </p>
            <p v-else-if="place.found === 'none' && place.choice === 'container'">
                <b>No container was found.</b> You chose the container, so Reel runs no checks until Devilbox shares this folder again, or you choose this Mac.
            </p>
            <p v-else-if="place.found === 'none' && place.known">
                <b>No container was found.</b> Devilbox shared this folder before, so Reel runs no checks until it does again, or you choose this Mac.
            </p>
            <p v-else-if="place.found === 'none'">On this Mac. No container was found.</p>
            <p v-else-if="place.closed"><b>No checks run yet.</b> Choose this Mac: {{ place.closed }}.</p>
            <p v-else-if="place.changed">
                <b>The container has changed since you allowed it.</b> Reel runs no checks there until you allow it again.
            </p>
            <p v-else-if="allowed">In the container. Allowed on {{ moment(place.allowedAt!) }}.</p>
            <p v-else>
                <b>Not chosen.</b> This project lives in a container, so Reel runs none of its checks and starts no task until you choose.
            </p>

            <template v-if="box && place.choice !== 'mac' && !place.signs && !place.closed">
                <dl class="pairs">
                    <dt>Container</dt>
                    <dd><code>{{ box.name }}</code>, Devilbox, {{ box.running ? 'running' : 'stopped' }}</dd>
                    <dt>Runs as</dt>
                    <dd><code>{{ box.user }}</code></dd>
                    <dt>Folder</dt>
                    <dd><code>{{ box.folder }}</code></dd>
                    <template v-if="allowed">
                        <dt>Trees of runs</dt>
                        <dd><code>{{ place.trees }}</code>, removed when a run is done</dd>
                    </template>
                </dl>
                <p v-if="!box.running" class="tone-fail">The container is not running. Start it: <code>{{ box.start }}</code></p>
                <p v-if="box.socket" class="tone-fail">
                    The container holds Docker's socket, which gives its code all of this Mac. Reel runs no checks there until that mount is gone.
                </p>
                <template v-if="allows && !place.changed">
                    <p><b>What code of a task can do there</b></p>
                    <p class="c2">
                        Access to Docker gives almost full rights on this Mac, and Reel's sandbox does not hold it. So Reel calls Docker itself and
                        gives the code no access to it. Inside the container the sandbox does not work either, and the code can:
                    </p>
                    <ul class="place-can">
                        <li v-if="ssh">read your SSH keys in <code>{{ ssh }}</code> and send them away: the container has the internet;</li>
                        <li v-else>reach the internet, and send away whatever it reads;</li>
                        <li>
                            read and change every project in <code>{{ place.shared }}</code>, this one too: <code>.env</code>, the tasks of Jig,
                            and <code>.git</code>, from where your own git may start its code on this Mac;
                        </li>
                        <li>read, change and empty the databases of all your Devilbox projects. Give the tests a database of their own;</li>
                        <li>reach programs that listen on this Mac;</li>
                        <li>leave a process behind that Reel does not find.</li>
                    </ul>
                </template>
                <details :open="place.changed">
                    <summary>All {{ box.mounts.length }} folders of this Mac the container has</summary>
                    <ul class="place-mounts">
                        <li v-for="m in box.mounts" :key="m.target" :class="{ new: m.new }">
                            <code>{{ m.source }}</code>
                            <code class="c2">{{ m.target }}</code>
                            <span class="c2">{{ m.write ? 'read, write' : 'read' }}{{ m.new ? ' · new' : '' }}</span>
                        </li>
                    </ul>
                </details>
                <p v-if="allowed" class="c2">One run at a time checks in this container. Turning it off holds from the next check.</p>
                <p v-else-if="!place.changed" class="c2">
                    Agents stay in the sandbox on this Mac either way. If the container gets another folder or user, Reel asks again. Kept on
                    this Mac only: the repository cannot turn it on.
                </p>
            </template>

            <div class="set-actions">
                <button v-if="allows" type="button" class="btn primary" :disabled="busy" @click="allow">Allow the checks in this container</button>
                <button v-if="place.choice !== ''" type="button" class="btn" :disabled="busy" @click="choose('')">Turn off</button>
                <button v-if="place.choice !== 'mac' && (box || place.signs || place.known || place.found !== 'none' || place.choice !== '')" type="button" class="btn" :disabled="busy" @click="choose('mac')">
                    Run them on this Mac
                </button>
            </div>
        </template>
        <p v-if="refusal" class="tone-fail" role="alert">{{ refusal }}</p>
    </section>
</template>
