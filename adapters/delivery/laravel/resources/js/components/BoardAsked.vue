<script setup lang="ts">
/** What became of the project Reel asked a tracker for last: where nobody knows, the person looks again or says. */
import { onBeforeUnmount } from 'vue'
import { tell } from '../actions'
import { called, stands, useStep, type PlaceEnd, type SetupPlace } from '../boardSetup'
import Icon from './Icon.vue'

const props = defineProps<{
    /** The address of a step. */
    to: (step: string) => string
    place: SetupPlace | null
    /** What the last answer said of it, and whether the person has to say whose the one there is. */
    why: string
    unnamed: boolean
}>()
const emit = defineEmits<{ ended: [how: PlaceEnd] }>()

const gone = new AbortController()
onBeforeUnmount(() => gone.abort())
const making = useStep('Reel did not answer. Reload the page: Reel keeps how the request ended.')
async function settle(word: 'look' | 'absent' | 'mine' | 'theirs') {
    const got = await making.step(tell<PlaceEnd>(props.to('/settle'), gone.signal, { named: props.place!.named, word }))
    if (got && !got.error) emit('ended', got)
}
</script>

<!-- The names are the tracker's: interpolated only, never markup. -->
<template>
    <div v-if="place?.state === 'asked'" class="banner unsure" role="alert">
        <Icon name="unknown" class="tone-unknown" />
        <div class="banner-text">
            <p>It is not known yet whether {{ called(place) }} was made at {{ stands(place) }}. {{ why }}</p>
            <p v-if="making.failed.value" class="tone-fail" role="alert">{{ making.failed.value }}</p>
            <div class="set-actions">
                <template v-if="unnamed">
                    <button type="button" class="btn" :disabled="making.busy.value" @click="settle('mine')">Yes, it is mine</button>
                    <button type="button" class="btn" :disabled="making.busy.value" @click="settle('theirs')">No, it is another's</button>
                </template>
                <template v-else>
                    <button type="button" class="btn" :disabled="making.busy.value" @click="settle('look')">Look again</button>
                    <button type="button" class="btn" :disabled="making.busy.value" @click="settle('absent')">It is not there</button>
                </template>
            </div>
        </div>
    </div>
    <p v-else-if="why" class="tone-fail" role="alert">{{ why }}</p>
</template>
