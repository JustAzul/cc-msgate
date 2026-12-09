package claude

import "fmt"

// reviewPrompt is the prompt of a review, which claude has no command of its
// own for: it names the change and tells the model to fetch the diff itself,
// read-only.
func reviewPrompt(target, ref string) (string, error) {
	var change string
	switch target {
	case "uncommitted":
		change = "the uncommitted changes in the working tree. Read them with `git status`, " +
			"`git diff HEAD` and the contents of the untracked files it lists."
	case "base":
		if ref == "" {
			return "", fmt.Errorf("claude: review --base needs a value")
		}
		change = fmt.Sprintf("the changes of this branch against %s. Read them with `git diff %s...HEAD`.", ref, ref)
	case "commit":
		if ref == "" {
			return "", fmt.Errorf("claude: review --commit needs a value")
		}
		change = fmt.Sprintf("the changes of commit %s. Read them with `git show %s`.", ref, ref)
	default:
		return "", fmt.Errorf("claude: review needs a target (base, uncommitted or commit), got %q", target)
	}
	return "Review " + change + "\n\n" +
		"You are read-only: fetch the diff yourself with the git commands named above, read the files " +
		"you need, and change nothing.\n\n" +
		"Report your findings ranked by severity, most severe first, each with the file and line " +
		"(file:line), what is wrong and why it matters. If you find no issues, say so plainly.\n", nil
}
