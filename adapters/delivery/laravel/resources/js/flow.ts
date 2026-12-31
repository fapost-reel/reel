// The page "Flow": the props its handler sends.
export interface FlowExecutor { runtime: string; provider: string; model: string }

export interface FlowStage {
    name: string
    /** 'gate', 'ship' and 'external' have no model to choose. */
    kind: 'stage' | 'gate' | 'ship' | 'external'
    executor: FlowExecutor
    /** Whose the model is, "" where the stage has none. */
    owner: '' | 'Reel' | 'Project' | 'Yours'
    /** This stage has a choice of its own, which can be taken back. */
    chosen: boolean
}

export interface FlowProps {
    providers: { title: string; runtime: string; provider: string; models: { name: string; note: string }[] }[]
    general: FlowExecutor | null
    conversations: FlowExecutor | null
    /** Who classifies now, and holds the conversations while no model is chosen for them. */
    classify: FlowExecutor
    routes: { class: string; stages: FlowStage[] }[]
    depth: string
    memory: string
    /** Why the process cannot be read, and why the choice cannot be, "" for each that can. */
    problem: string
    broken: string
}
