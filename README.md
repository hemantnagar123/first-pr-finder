# First PR Finder

Finds open-source issues that are really free to work on, in projects that reply to newcomers.

**Live:** https://first-pr-finder.onrender.com

- **Collector:** finds every active project with beginner issues, in all languages, and reads the issues and comments through GitHub's GraphQL API. The projects wait in a queue: each run checks the ones that waited longest, and slows down when GitHub's hourly limit is nearly used up. The site shows a language only after its answers were tested.
- **Project ratings:** measures how quickly a project replies to pull requests from outsiders, and how many it merges.
- **Free, Maybe taken or Taken:** replays the comments of an issue from oldest to newest and tracks who asked for it and who was given it. It also searches open pull requests for words like "Fixes #123", because GitHub links only some of them. If a pull request got no new code for 6 months, the issue is Maybe taken instead of Taken. The same goes for an issue that is still open although a merged pull request says it solved it.
- **Open-source events:** an issue shows if its project took part in LFX Mentorship, or its organisation in Google Summer of Code, and in which years. The lists come from [Google](https://summerofcode.withgoogle.com) and the [CNCF](https://github.com/cncf/mentoring), so LFX covers only cloud projects.
- **Project docs:** once a week, saves the README, the contributing guide and the docs about setup, building and testing of up to 400 good projects, split into sections.
- **Search in the docs:** finds the sections that fit a question by meaning, with `bge-m3` on Cloudflare Workers AI. When the free daily limit is used up, it searches by words in Postgres instead. Try it with `go run ./cmd/search -repo owner/name "how do I run the tests?"`.
- **Questions about a project:** under an issue, visitors can ask about the project's docs. `glm-4.7-flash` on Cloudflare Workers AI writes a short answer from the 5 best sections, with links to them. A command that is not word for word in those sections gets a warning. If the docs have no answer, the site says so and shows the closest sections.
- **Limits:** 10 AI answers a day per browser, 50 per network and 300 for the whole site, so the free plan is enough. Visitors see how many are left. Saved answers cost nothing. IP addresses are only kept as fingerprints that change every day.
- **Unclear comments:** word rules read most comments. `gemma4:e4b`, a small open model, reads the recent ones the rules do not understand.
- **Wrong answers:** the collector remembers every answer it gave. An issue called Free counts as wrong if someone had claimed it, or opened a pull request for it, before that. `go run ./cmd/report` shows the numbers for each language.
- **Website:** one page of plain HTML, CSS and JavaScript, served by the same Go program as the API.
- **Schedule:** GitHub Actions refreshes the data about every 6 hours, for up to two hours each time.

Built with Go and Postgres.

## Run it

You need Go, Docker and a GitHub token without extra permissions.

1. Copy `.env.example` to `.env` and add your token.
2. `docker compose up -d --wait`
3. `go run ./cmd/migrate`
4. `go run ./cmd/collector`
5. `go run ./cmd/measure`
6. `go run ./cmd/docs`
7. `go run ./cmd/events`
8. `go run ./cmd/api`, then open http://localhost:8080

Run the tests with `go test ./...`.
