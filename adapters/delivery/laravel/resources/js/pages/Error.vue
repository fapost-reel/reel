<script setup lang="ts">
import { Link } from '@inertiajs/vue3'

defineProps<{ error: { status: number; message: string } }>()
</script>

<template>
    <main class="empty">
        <h1>{{ error.status }}</h1>
        <p>{{ error.message }}</p>
        <p><Link class="btn" href="/">Back to the start</Link></p>
    </main>
</template>
