# Demo

The [demo](https://project-checky.github.io/Checky/) is the real dashboard with the analysis of Artemis, saved as files for
GitHub Pages. It needs no server and calls no model.

```sh
demo/build.sh /tmp/demo                                  # takes a few minutes
node demo/serve.mjs /tmp/demo/site /Checky 4750          # http://127.0.0.1:4750/Checky/
demo/check.sh http://127.0.0.1:4750/Checky               # clicks through it, needs playwright-cli
```

- `clean.mjs` copies the results without e-mail addresses, unsaved questions and names in "knowledge island" findings
- `record.mjs` opens every page of the running dashboard and saves it
- `shim.js` runs in the browser and answers the requests of Next.js from the saved files
- `serve.mjs` behaves like GitHub Pages

Not every combination of filters is saved. If one is missing, the page drops the filter and says so. `DEMO_REPOS="artemis kafka"`
adds a repository. The build fails above 700 MB, because GitHub Pages stops at 1 GB.
