---
name: slide
summary: Write a presentation as a single HTML file from a template
description: Writes a presentation as a single HTML file from saki's template, so that slides look and work the same in every repository. Use when a human asks for slides, a slide deck, or a presentation for a talk. Do not use when a file format such as PowerPoint or Google Slides is asked for.
---

## The Template

`saki skill show slide templates/slide.html` prints the template: a single HTML file with its CSS and JavaScript in it, which reads no other file.
A slide made from it can be opened from the disk (`file://`), handed to others, and shown in the panel of `saki serve`, and later changes of the template don't change it.

- Every slide fills the window. Every size is a multiple of the unit `--u`, which scales a 1280x720 design so that a 1280x720 area fits the window. A slide which fits in 1280x720 fits any window
- The page number is added to each slide
- Pages turn with ← → / Space / Enter / PageUp / PageDown / Home / End, and with a click (the left third goes back). Shift+Space goes back
    - Keys with Alt, Ctrl, or Cmd are left to the browser
    - Enter on a link chosen with Tab opens the link
    - A click on a link, and a drag selecting text, don't turn the page. Selecting a word with a double click isn't supported: its first click turns the page
    - The first click into the slide in the panel of `saki serve` only moves the focus
- Web links open in a new tab
- The page is in the hash of the URL: `slide.html#3` opens the third page, and changing the hash moves to its page

The template has an example of each part: a cover, bullets, two columns and a box, a table, boxes and arrows, and a summary. Keep the parts the slides need, and delete the others.

## Steps

1. Decide where to put the slide
    - In a task of dev-flow, put it in `tasks/<task id>/`, where the panel of `saki serve` shows it
    - Otherwise, ask the human
    - Name it `slide-<topic>.html`
1. Write the template to the file, and set `lang` of `<html>` and `<title>` to the slides'

    ```sh
    saki skill show slide templates/slide.html > slide-<topic>.html
    ```

1. Replace the example slides with the content. Each slide is a `<section class="slide">`
    - Don't change the CSS and the JavaScript of the template
    - Add CSS to `<style>` for what the parts don't cover, writing sizes in the unit, such as `calc(20 * var(--u))`. Sizes in `px` don't scale
1. Write the content
    - One topic per slide, and about six bullets at most
    - About one slide per minute of the talk
    - Link the sources of claims and the things referred to
1. Check that every slide fits (see "Checking the Slides")
1. Tell the human the path of the file, and, in a task of dev-flow, that the panel of `saki serve` shows it

## Checking the Slides

Take a screenshot of each page with headless Chrome at 1280x720, and look at the images: no text overflows the slide or overlaps another.
Take screenshots rather than measuring with JavaScript: headless Chrome lays out the screenshot at the window size, while the size JavaScript sees is smaller.

```sh
chrome="/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" # google-chrome on Linux
dir=$(mktemp -d)
for i in 1 2 3; do # every page
  "$chrome" --headless --disable-gpu --hide-scrollbars --window-size=1280,720 \
    --screenshot="$dir/$i.png" "file://$PWD/slide-<topic>.html#$i"
done
```

If Chrome isn't available, tell the human that the slides weren't checked. Don't say that they fit.
