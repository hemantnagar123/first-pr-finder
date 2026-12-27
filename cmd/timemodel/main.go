// Command timemodel measures how fast a model reads comments on this machine.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"time"

	"github.com/hemantnagar123/first-pr-finder/internal/claim"
)

// Made-up comments with the usual lengths. They are all different, because
// Ollama answers a repeated question faster.
var comments = []struct {
	text       string
	maintainer bool
	want       string
}{
	{"I'd like to work on this. Can you assign it to me?", false, "asks"},
	{"Go ahead, looking forward to the PR!", true, "gives"},
	{"I can reproduce this on 2.4.1 with the default config. The export finishes, but the last page is missing whenever the row count is an exact multiple of the page size. With 101 rows it works, with 100 it does not. The log shows no error, only that the reader was closed. I tested on Linux and macOS and both behave the same way.", false, "nothing"},
	{"Hi! I looked into this and the cause seems to be in the retry loop: the timer is created once and never reset, so the second attempt fails straight away. My plan is to create the timer inside the loop, add a test with a fake clock that checks three attempts, and update the page about timeouts in the docs. I would keep the public options as they are, so nothing changes for people who already use them. I expect the change to touch two files plus the test. If that sounds right I will open a pull request this weekend.", false, "asks"},
	{"Sorry, exams are coming up and I won't get to this. Someone else should take it.", false, "gives_up"},
	{"There has been no progress for a month, so I'm removing the assignment. Anyone who wants to fix this is welcome to start.", true, "reopens"},
	{"Thanks for the detailed report. This happens because the cache key leaves out the language, so the first language that is requested wins for everybody. We talked about it in the last meeting and want to change the key format in the next minor version, together with the other cache changes, so that people only have to clear their cache once. Until then you can switch the cache off for that route, which costs a little speed but gives the right result.", true, "nothing"},
	{"Is anyone still on this? The last comment is from spring. If nobody is, I'd take the part about the command line flags first and leave the config file for a second change. I have already built the project locally and the tests pass. I read the contributing guide too, and I would start with a failing test for the short form of the flag, then fix the parser, then add the flag to the help text and the docs. Please tell me if you would rather have it all in one change.", false, "asks"},
	{"@sam-example would you be up for sending a fix? It should be a small change in the parser.", true, "invites"},
	{"Opened a draft for the first half: it moves the date helpers into their own package and adds tests for leap years. The second half, replacing the old calls, follows once this is reviewed.", false, "asks"},
	{"I measured it again with the newest release. Start-up went from 2.1 to 1.4 seconds on my machine, and memory use is about the same as before. Most of the time is now spent reading the plugin folder, which has 340 files here. If I empty that folder, start-up takes 0.3 seconds. So the plugin scan is what is left to improve, and the parser no longer shows up in the profile at all. I can share the full profile if that helps.", false, "nothing"},
	{"Does this also affect the 1.x branch, or only main?", false, "nothing"},
}

func main() {
	url := flag.String("url", "http://127.0.0.1:11434", "address of Ollama")
	name := flag.String("model", "gemma4:e4b", "model to time")
	flag.Parse()
	if err := run(claim.Model{URL: *url, Name: *name}); err != nil {
		log.Fatal(err)
	}
}

func run(model claim.Model) error {
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Minute)
	defer cancel()

	start := time.Now()
	if _, err := model.Read(ctx, "Hello.", false); err != nil {
		return err
	}
	fmt.Printf("%s loaded in %.0f s\n\n", model.Name, time.Since(start).Seconds())

	var total time.Duration
	right := 0
	for _, comment := range comments {
		start := time.Now()
		got, err := model.Read(ctx, comment.text, comment.maintainer)
		if err != nil {
			return err
		}
		took := time.Since(start)
		total += took
		if got == comment.want {
			right++
		}
		fmt.Printf("%5.1f s  %3d letters  %-8s (expected %s)\n", took.Seconds(), len(comment.text), got, comment.want)
	}
	each := total / time.Duration(len(comments))
	fmt.Printf("\n%.1f s per comment, %d of %d as expected\n", each.Seconds(), right, len(comments))
	fmt.Printf("260 comments would take about %.0f minutes\n", (260 * each).Minutes())
	return nil
}
