<script setup lang="ts">
import { Link } from '@inertiajs/vue3'
import LineMark from '../components/LineMark.vue'

defineProps<{ error: { status: number; message: string } }>()
</script>

<template>
    <main class="empty">
        <LineMark />
        <h1>{{ error.status }}</h1>
        <p>{{ error.message }}</p>
        <p><Link class="btn" href="/">Back to the start</Link></p>
    </main>
</template>
