# Themes and typesetting

A theme controls the appearance of a logical book in either reading layout. Horizontal measurements use terminal cells. Vertical measurements use rows. Page numbers and footer progress have separate settings and positions. [Reading session](reading-session.md)

## Requirements and defaults

| ID | Element | Behavior |
| --- | --- | --- |
| TYPE-01 | Page | Configure top, bottom, left and right padding independently. Each defaults to 1. Fit padding to the available area and leave room for text on small pages. |
| TYPE-02 | Paragraph | Configure color, alignment, first-line indent and spacing independently. Default to the page text color, justified alignment, a first-line indent of **4 cells** and **1 blank row** between paragraphs. Zero disables the corresponding indent or spacing. Apply the configured indent to the first line of each paragraph and subheading. Wrapped continuations and explicit line breaks receive no additional indent. |
| TYPE-03 | Justification and dialogue | Support left, center, right and justified alignment. For justification, distribute spare cells between words on wrapped lines. Keep the final line and a line ending at an explicit break at the left. Preserve the first-line indent. After an opening hyphen, en dash or em dash, preserve zero or one space and distribute any extra width among later words. |
| TYPE-04 | Author and book title | Give each its own color, alignment and indent. Both default to centered with a configured indent of 3 cells. Left alignment reserves the indent at the left edge, right alignment reserves it at the right edge, and centering uses the full text width. Apply the edge indent to wrapped lines too. |
| TYPE-05 | Chapter title | Configure color, uppercase conversion, alignment, prefix, suffix and vertical spacing. Defaults are uppercase, centered, prefix `--== `, suffix ` ==--`, 2 blank rows above and 1 below. Lay out the complete title in one line when it fits within 75% of the usable page width, including any affixes. Use affixes only when the decorated title fits on one line. For a longer title, use the fewest lines that fit the limit and balance their widths. Break between words wherever possible and align each line separately. |
| TYPE-06 | Chapter page break | Keep the complete chapter heading and its margins with the first following text row or complete illustration, including the illustration's margins. If the group fits only on a fresh page, move it there together. Scale down a tall opening illustration to fit with its heading. Reduce heading margins on short pages to make room for opening content. A title taller than a page must still be readable by turning pages. |
| TYPE-07 | Page numbers and colors | Enable page numbers by default. Configure their color, page and terminal backgrounds, page text, page borders, and dialog foreground and background. Derive progress shades from the terminal background and page text color. Apply the active theme to existing pages when switching. |
| TYPE-08 | Gruvbox | Provide medium-contrast dark and light variants using the fixed xterm-256 palette. Treat the book title and chapter titles like Markdown H1/H2, subheadings like H3 and quotations like blockquotes. Preserve the book's text and semantic structure while applying these presentation roles. |
| TYPE-09 | Additional themes | Provide Catppuccin Frappé, Latte, Macchiato, and Mocha, plus Cyberdream, Darcula, Everforest, Kanagawa Wave, Moonfly, Nightfox, Nord, Nordic, One Dark, Rosé Pine, and Tokyo Night alongside the Gruvbox variants. Adapt their colors to the reader's presentation roles using xterm-256 indices. |
| TYPE-10 | Book images | Show embedded PNG, JPEG and GIF images in FB2 and EPUB books using the Kitty graphics protocol where available, and xterm-256 half-block characters elsewhere. Fit both renderings to the same page area. Place the cover at the start of the book. Center each complete illustration within one page with one empty row above and below when the page has at least three content rows. Keep alternative text when present and preserve text offsets across terminals. Hide images while a dialog is open. |
| TYPE-11 | Quotations and definitions | Inset every line of a block quotation, epigraph, definition term or definition by 3 cells and left-align it. Apply the quotation color to quotations and epigraphs. For EPUB inline quotations, apply the same treatment to the logical line containing the quote. Nested block quotations and definitions add an inset. |
| TYPE-12 | Lists | Use a dash for each item in both ordered and unordered EPUB lists. Reserve 3 cells per nesting level. Put the dash in the middle of the final three-cell inset and align wrapped lines, explicit line breaks and subsequent paragraphs with the item text. Use paragraph spacing between items, including items containing only a heading. Headings within list items use subheading styling and the list inset. |
| TYPE-13 | Preformatted text | Inset EPUB preformatted blocks by 3 cells on each side. Preserve source line breaks, blank lines and spaces, expand tabs at eight-cell stops, and wrap long lines without discarding whitespace. |
| TYPE-14 | Inline typography | Show emphasis in italics on terminals that support it. Combine bold and italic when both styles apply. Preserve styles through wrapping and alignment. Render superscript as `^{text}` and subscript as `_{text}` in EPUB and FB2 when they contain visible content. Compare printed titles and bylines with catalog metadata using their logical text. |
| TYPE-15 | Thematic breaks | Center `***` at explicit EPUB thematic breaks. Use the number of asterisks that fits on a narrow page. Let chapter headings mark transitions between chapters, spine documents and FB2 bodies. Recognize a matching chapter heading after a leading thematic break and start its chapter preview at the heading. |

Reduce insets and omit a list marker when needed to leave room for text on a narrow page. When wrapping or justifying text, keep each grapheme cluster intact, including in chapter headings. If a cluster is wider than the text area, preserve its reading position but do not display a fragment of it. List markers, script delimiters and rendered thematic breaks are display formatting and add no bytes to the logical reading position.

**Known discrepancy for TYPE-02.** Both shipped Gruvbox presets currently set `ParagraphIndent` to 2. The existing indent test exercises an explicit value of 4. It does not verify the preset default. [Theme presets](../internal/tui/theme.go) · [Pagination tests](../internal/tui/pages_test.go)

### Gruvbox color roles

These are zero-based xterm indices for the current presets. The earlier yellow title and dark-gray page-number defaults preceded the switch to role-based Gruvbox colors.

| Role | Dark | Light |
| --- | ---: | ---: |
| Terminal and page background | 235 | 229 |
| Page text and inherited paragraph color | 223 | 237 |
| Book title and chapter, bold green | 142 | 100 |
| Subheading, bold yellow | 214 | 136 |
| Author and dialog foreground | 144 | 241 |
| Quotation and page number | 245 | 243 |
| Page border | 241 | 144 |
| Dialog background | 237 | 223 |

The additional presets use the four official Catppuccin palettes and the Neovim palettes for Darcula, Kanagawa Wave, Rosé Pine Main, and Tokyo Night's Night variant. [Catppuccin palette](https://catppuccin.com/palette/) · [Darcula palette](https://github.com/xiantang/darcula-dark.nvim/blob/main/colors/themes/darcula.json) · [Kanagawa palette](https://github.com/rebelot/kanagawa.nvim/blob/master/lua/kanagawa/colors.lua) · [Rosé Pine palette](https://rosepinetheme.com/palette/) · [Tokyo Night palette](https://github.com/folke/tokyonight.nvim/blob/main/extras/lua/tokyonight_night.lua)

The other presets use the default dark Cyberdream, medium-contrast dark Everforest, Moonfly, Nightfox, Nord, Nordic, and dark One Dark palettes. [Cyberdream](https://github.com/scottmckendry/cyberdream.nvim#-palette) · [Everforest](https://github.com/sainnhe/everforest/blob/master/autoload/everforest.vim) · [Moonfly](https://github.com/bluz71/vim-moonfly-colors/blob/master/lua/moonfly/init.lua) · [Nightfox](https://github.com/EdenEast/nightfox.nvim/blob/main/lua/nightfox/palette/nightfox.lua) · [Nord](https://github.com/shaunsingh/nord.nvim/blob/master/lua/nord/named_colors.lua) · [Nordic](https://github.com/AlexvZyl/nordic.nvim/blob/main/lua/nordic/colors/nordic.lua) · [One Dark](https://github.com/navarasu/onedark.nvim/blob/master/lua/onedark/palette.lua)

## Acceptance examples

| Given | When | Then |
| --- | --- | --- |
| A paragraph wraps across lines and pages | Render with indent 4 and spacing 1 | Only its first line starts four cells in. Exactly one automatic blank row separates consecutive paragraphs. An explicit break keeps the next line within the same paragraph. |
| A justified line begins with `—   Hello there` | Expand the line to fill its available width | The opening reads `— Hello`. With `—Hello` in the source it reads `—Hello`. The same rule applies to `-` and `–`. |
| A right-aligned author and a centered title both have indent 3 | Render in a 20-cell text area | The author's rightmost cell is cell 17, counting from 1. The title is centered across all 20 cells. A left-aligned author starts at cell 4. |
| A chapter is named “Chapter II” | Render the default style with enough room | The centered title reads `--== CHAPTER II ==--`, with two empty rows above and one below. Ordinary paragraphs retain their case. |
| A chapter title reads “alpha beta gamma delta” | Render with a usable page width of 22 cells | The title wraps to `ALPHA BETA` and `GAMMA DELTA` without a prefix or suffix. |
| A full page can fit five text rows and only four remain | Lay out a one-line chapter title with default margins and one following text row | The preceding page ends early. The next page contains two empty rows, the heading, one empty row and the first row of text. |
| A book contains a title, a chapter, a subheading and a quotation | Switch between the dark and light themes | The title and chapter remain bold green, the subheading bold yellow and the quotation muted, using the respective palette above. |
| An EPUB list item wraps and contains a nested list | Render in a narrow text area | The outer text starts at cell 4 and nested text at cell 7 when space permits. Each item has one dash, and its continuation aligns with its text. |
| A preformatted block has leading spaces, an empty line and a long line | Reflow the page at a narrower width | The whitespace remains visible and the long line wraps inside the insets. |
| An unbroken word contains a letter with a combining accent at the wrap boundary | Narrow the text area so the cluster no longer fits on the row | The letter and its accent wrap together. |
| A styled passage wraps across two pages and a subsequent chapter begins in a new spine document | Resize and open the chapter from Chapters | The inline styles follow the text. The chapter uses the standard heading layout with no automatic separator. |

Run `go test ./internal/tui` for paragraph layout, dialogue, title-page rendering and chapter break examples. Inspect a real book in both themes for terminal color and frame rendering. [Typesetting tests](../internal/tui/pages_test.go)
