<script setup lang="ts">
import { Link } from '@inertiajs/vue3'
import { onBeforeUnmount, onMounted } from 'vue'
import AppLayout from '../components/AppLayout.vue'
import AskedReviews from '../components/AskedReviews.vue'
import CardBoard from '../components/CardBoard.vue'
import Icon from '../components/Icon.vue'
import OpenPulls from '../components/OpenPulls.vue'
import { useClock } from '../clock'
import { frameProps, reload, useLive } from '../socket'
import type { Frame, Reviews } from '../types'

/** What goes on with people outside Reel. Nothing is decided here: a question leads to the page of its run. */
const props = defineProps<Frame & { reviews: Reviews }>()

// A request may stand under another folder of the repository, so every project is listened to.
const connection = useLive({ project: '', run: () => '', pause: 1000, request: () => ({ only: [...frameProps, 'reviews'] }) })
const clock = useClock(() => props.now, () => connection.value === 'live')
// Which tasks are closed is in Jig's folders, and Jig writes no event of it.
const reread = () => void reload(['reviews'])
onMounted(() => window.addEventListener('focus', reread))
onBeforeUnmount(() => window.removeEventListener('focus', reread))
</script>

<template>
    <AppLayout :frame="$props" :connection="connection" section="reviews">
        <template #title><h1>Reviews and board</h1></template>
        <div class="reviews">
            <p v-if="reviews.held" class="banner quiet">
                <Icon name="pause" />
                <span class="banner-text">Reel holds git in this project until you have looked at files that a check changed, so nothing here is read meanwhile. <Link :href="'/projects/' + project.id + '/settings'">Settings</Link></span>
            </p>
            <AskedReviews :requests="reviews.requests" :held="reviews.held" :clock="clock" />
            <OpenPulls :pulls="reviews.pulls" :clock="clock" :address="'/projects/' + project.id" />
            <CardBoard :board="reviews.board" :address="'/projects/' + project.id" />
        </div>
    </AppLayout>
</template>
