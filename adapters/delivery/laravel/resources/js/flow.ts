// The page "Flow": the props its handler sends.
export interface FlowExecutor { runtime: string; provider: string; model: string }

export interface FlowStage {
    name: string
    /** 'gate', 'ship' and 'external' have no model to choose. */
    kind: 'stage' | 'gate' | 'ship' | 'external'
    executor: FlowExecutor
    /** Whose the model is, "" where the stage has none; General, Every and Class are the person's. */
    owner: '' | 'Reel' | 'Project' | 'General' | 'Every' | 'Class'
    /** This stage has a choice for every class, which can be taken back. */
    chosen: boolean
    /** The model and its owner without a choice for this class alone, and that choice. */
    every: FlowExecutor
    everyOwner: FlowStage['owner']
    here: FlowExecutor | null
    /** The kinds of route, classes and 'release', that have a choice of their own for this stage. */
    classes: string[]
}

export interface FlowProps {
    providers: { title: string; runtime: string; provider: string; models: { name: string; note: string }[] }[]
    general: FlowExecutor | null
    conversations: FlowExecutor | null
    /** Who classifies now, and holds the conversations while no model is chosen for them. */
    classify: FlowExecutor
    /** class is a class, 'release', or "" for a task with no class. unshown are the choices for stages not in the route shown. */
    routes: { class: string; stages: FlowStage[]; unshown: { name: string; executor: FlowExecutor }[] }[]
    depth: string
    memory: string
    /** Why the process cannot be read, and why the choice cannot be, "" for each that can. */
    problem: string
    broken: string
}
