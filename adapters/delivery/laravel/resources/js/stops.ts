// One sentence for what stopped a run at a stage, as the run's page and the release page say it alike.
export function stopSentences(stage: string, { reReview = false, unproven = false } = {}) {
    return {
        question: 'A question was asked at ' + stage + '.',
        circling: stage + ' has asked questions for the third time.',
        review: reReview ? 'A review found a P0 or a P1, and two repairs did not settle it.' : 'A review found a P0 or a P1.',
        attempts: 'No attempt is left at ' + stage + '.',
        unknown: 'Nobody knows how the last attempt of ' + stage + ' ended.',
        access: 'The executor of ' + stage + ' cannot be reached as it is set up.',
        verification: unproven ? 'The work could not be proven here.' : 'The verification did not pass.',
        hooks: 'A script of the project refused at ' + stage + '.',
        stopped: stage + ' was stopped.',
        paused: 'The run is paused.',
        discussed: 'The run waits for what comes of a conversation about ' + stage + '.',
    }
}
