package github

import "regexp"

type User struct {
	Login string
	Type  string // User, Bot, ...
}

// OnTeam says whether someone belongs to the project, judging by the
// authorAssociation GitHub puts on their comments and pull requests.
func OnTeam(association string) bool {
	return association == "OWNER" || association == "MEMBER" || association == "COLLABORATOR"
}

// Many bots use ordinary accounts, so their names are the only clue.
var botName = regexp.MustCompile(`(?i)bot\b|robot|codecov|coderabbit|copilot|commenter|cla-?assistant|-ci\b|dependabot|renovate|gemini|sonar|coveralls|-testing$|-agent$`)

// IsBot also returns true for deleted accounts, which we know nothing about.
func IsBot(user *User) bool {
	return user == nil || user.Type == "Bot" || botName.MatchString(user.Login)
}
