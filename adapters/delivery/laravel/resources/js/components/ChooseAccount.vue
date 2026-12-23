<script setup lang="ts">
/** The logins to send the project's work as, when there is a choice to make. */
defineProps<{ logins: string[]; current?: string; busy: boolean }>()
defineEmits<{ choose: [login: string] }>()
</script>

<template>
    <div class="accounts">
        <p>Send the work of this project as:</p>
        <div class="actions">
            <button v-for="login in logins" :key="login" type="button" class="btn" :aria-pressed="current === login" :disabled="busy" @click="$emit('choose', login)">{{ login }}</button>
        </div>
    </div>
</template>
