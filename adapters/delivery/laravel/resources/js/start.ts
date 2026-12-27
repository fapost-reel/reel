// Starting a run of a task by hand, with the choice of an account where the start asks for one.
import { ref } from 'vue'
import { useAction } from './actions'

interface Then {
    started?: () => void
    /** The start was refused for another reason than the account. */
    refused?: () => void
    /** The account was chosen with no start waiting for it. */
    chosen?: () => void
    /** The person stays on this page rather than being led to the run. */
    stay?: boolean
}

export function useStart(address: (path: string) => string, then: Then = {}) {
    const { busy, refusal, post } = useAction()
    /** The logins to choose from, while there is a choice to make. */
    const logins = ref<string[]>([])
    /** The task whose start waits for the account. */
    const waiting = ref('')
    const starting = ref('')

    function start(task: string) {
        starting.value = task
        logins.value = []
        post(address('/runs'), then.stay ? { task, stay: true } : { task }, {
            onSuccess: then.started,
            onError: (errors) => {
                if (!errors.accounts) return void then.refused?.()
                waiting.value = task
                logins.value = errors.accounts.split(',')
            },
        })
    }

    function choose(login: string) {
        const task = waiting.value
        post(address('/account'), { login }, {
            onSuccess: () => {
                logins.value = []
                waiting.value = ''
                // After the request that chose has ended, or the next one is taken for a second press.
                setTimeout(() => (task ? start(task) : then.chosen?.()))
            },
        })
    }

    return { busy, refusal, logins, waiting, starting, start, choose }
}
