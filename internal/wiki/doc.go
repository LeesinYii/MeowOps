// Package wiki maintains the personal knowledge bundle: a directory of
// Markdown pages in the Open Knowledge Format, plus the inbox that other tools
// deliver into.
//
// The package knows nothing about where a page came from. A WeChat article, a
// typed note, a Word document and a PDF all arrive as the same thing — a
// Markdown file in inbox/ with a fixed frontmatter — so this bundle keeps
// working when the tool that delivered the material is not built in, or is not
// installed at all.
//
// # Layout
//
//	<root>/
//	  wiki.yaml        settings, written once on open
//	  program.md       the charter the maintenance loop answers to
//	  index.md         the generated index over every page
//	  inbox/           deliveries waiting to be taken in
//	  sources/         one page per piece of material
//	  concepts/        one page per idea the material taught
//	  projects/        one page per external project
//	  claims/          one page per checkable statement
//	  people/          one page per person worth remembering
//	  .wiki/           local cache; safe to delete, worth gitignoring
//
// # What this package does and does not do
//
// It reads and writes pages, takes inbox deliveries in, generates the index and
// reports links that point nowhere. It does not summarise, cluster, rank or
// score: those belong to the maintenance loop, which runs an agent over this
// bundle. Keeping the mechanical half free of any model call is what lets the
// bundle be built, browsed and checked on a machine with no agent at all.
package wiki
