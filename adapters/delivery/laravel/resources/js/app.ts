import { createInertiaApp } from '@inertiajs/vue3'
import { createApp, h, type DefineComponent } from 'vue'
import '../css/app.css'
import { nextLine } from './line'
import { configureSocket } from './socket'
import { startTheme } from './theme'
import { startView } from './view'

startTheme()
startView()
configureSocket()
// Two tabs of two Reels are told apart by their titles.
if (nextLine()) document.title = 'Reel Next'

// Every page is in one bundle: the program carries them all, so nothing is gained by splitting.
const pages = import.meta.glob<{ default: DefineComponent }>('./pages/*.vue', { eager: true })

createInertiaApp({
    resolve: (name) => pages['./pages/' + name + '.vue'],
    setup({ el, App, props, plugin }) {
        createApp({ render: () => h(App, props) })
            .use(plugin)
            .mount(el!)
    },
})
