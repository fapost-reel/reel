package artifacts

// Defect is the title and the goal of a task that mends what the merged run of the task broke, in the
// words of the person who marked it. Reel's own words come first and the person's follow them on the
// same line, so that none of theirs is a heading or a line Jig reads.
func Defect(run, task, text string) (title, goal string) {
	text = clean(text)
	title = "Mend what " + task + " broke: " + text
	if short, cut := cutRunes(title, breakageTitle); cut {
		title = short + "…"
	}
	return title, "The merged run " + run + " of the task " + task + " brought a defect that was found after the merge. Find its cause and mend it.\n\n" +
		"What broke, in the words of the person who marked it: " + text
}
