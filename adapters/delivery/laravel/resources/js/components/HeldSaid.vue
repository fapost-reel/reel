<script setup lang="ts">
import { Link } from '@inertiajs/vue3'
import type { Held } from '../starts'
import Icon from './Icon.vue'

/** Why a start by hand would be refused, in full, with the way to ask again. */
defineProps<{ held: Held; /** The project's address. */ at: string; /** Other reasons, said elsewhere. */ more?: number; /** The question is on its way. */ asking?: boolean }>()
const emit = defineEmits<{ again: [] }>()
</script>

<template>
    <p class="banner quiet held-said">
        <Icon name="pending" />
        <span class="banner-text">
            <b>Cannot be run by hand now:</b> {{ held.why }}
            <Link v-if="held.run" :href="at + '/runs/' + held.run">Open the run</Link>
            <template v-if="more"> And {{ more === 1 ? '1 more reason' : more + ' more reasons' }}, said at the tasks.</template>
        </span>
        <button type="button" class="btn small" :disabled="asking" @click="emit('again')">{{ asking ? 'Checking' : 'Check again' }}</button>
    </p>
</template>
