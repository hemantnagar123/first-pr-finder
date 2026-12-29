# First PR Finder

**Find an open-source issue nobody has taken yet, in a project that replies to newcomers.**

**Live:** https://first-pr-finder.onrender.com

An issue without an assignee can still be taken: someone asked for it in a comment, or has a pull request open. First PR Finder reads those comments and pull requests for over 16,000 beginner issues, and shows which ones are really free.

## What you can do

- **Pick your languages:** Go, Python, TypeScript, JavaScript, Rust, Java and C++, in any mix.
- **See who replies:** projects show how quickly the team usually answers newcomers and how many of their pull requests it merges.
- **Know why:** each issue is Free, Maybe taken or Taken, with the reason next to it.
- **Prepare for events:** filter by Google Summer of Code organisations and LFX Mentorship projects, and see the years they took part.
- **Ask a project's docs:** "How do I run the tests?" gets a short answer with links to the exact sections it came from.

## How it works

- **Collector:** goes through every active GitHub project with beginner issues, using the GraphQL API. The projects wait in a queue, so each run continues with the ones that waited longest, and it adapts its speed to GitHub's hourly limit.
- **Claims:** replays an issue's comments from oldest to newest and tracks who asked for it and who was given it. Word rules read most comments, and `gemma4:e4b`, a small open model, reads the unclear ones.
- **Pull requests:** searches for words like "Fixes #123", which finds work that GitHub itself does not link to the issue.
- **Project ratings:** measures reply times and merge rates from the pull requests of outsiders.
- **Docs search (RAG):** splits the setup, build and test docs of up to 400 projects into sections and finds the right ones by meaning, with `bge-m3` embeddings and pgvector. Word search in Postgres is the built-in backup.
- **Answers with sources:** `glm-4.7-flash` answers from the 5 best sections only. Every command is compared with the docs word for word, and visitors see which ones to double-check.
- **Fair use:** rate limits work per browser, per network and for the whole site, and the page shows how many answers are left today. Repeated questions are answered from a cache.
- **Privacy:** IP addresses are kept only as fingerprints that change every day, and visits are counted without cookies.
- **Quality checks:** the collector remembers every status it gave and compares it with the claims and pull requests that turn up later. `go run ./cmd/report` shows the result for each language, and a language joins the site after its answers were tested.
- **Automatic updates:** GitHub Actions refreshes the data about every 6 hours.

## Built with

| Part | Technology |
|---|---|
| Collector and API | Go |
| Database | Postgres with pgvector, on Neon |
| Website | HTML, CSS and JavaScript, built into the Go program |
| AI models | Ollama and Cloudflare Workers AI |
| Hosting and automation | Render and GitHub Actions |

Event data comes from [Google Summer of Code](https://summerofcode.withgoogle.com) and the [CNCF's LFX Mentorship lists](https://github.com/cncf/mentoring).

## Run it

You need Go, Docker and a GitHub token without extra permissions.

1. Copy `.env.example` to `.env` and add your token. The AI settings are optional.
2. `docker compose up -d --wait`
3. `go run ./cmd/migrate`
4. `go run ./cmd/collector`
5. `go run ./cmd/measure`
6. `go run ./cmd/docs`
7. `go run ./cmd/events`
8. `go run ./cmd/api`, then open http://localhost:8080

Try the docs search with `go run ./cmd/search -repo owner/name "how do I run the tests?"`, and run the tests with `go test ./...`.
