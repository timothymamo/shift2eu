package pdfreport

import (
	"strconv"
	"strings"
)

// structRole is one of the standard structure types the tagged PDF uses (ISO
// 32000-1, 14.8.4): no other type, so the file needs no role map (PRD #891,
// decided in the PRD). It is a fixed set, never a string, so no text of the
// report can become a PDF name.
type structRole uint8

const (
	roleDocument structRole = iota
	roleParagraph
	roleH1
	roleH2
	roleH3
	roleList
	roleListItem
	roleLabel
	roleListBody
	roleTable
	roleRow
	roleHeader
	roleCell
	roleSpan
)

// roleNames holds each role's PDF name, without its slash.
var roleNames = [...]string{
	roleDocument:  "Document",
	roleParagraph: "P",
	roleH1:        "H1",
	roleH2:        "H2",
	roleH3:        "H3",
	roleList:      "L",
	roleListItem:  "LI",
	roleLabel:     "Lbl",
	roleListBody:  "LBody",
	roleTable:     "Table",
	roleRow:       "TR",
	roleHeader:    "TH",
	roleCell:      "TD",
	roleSpan:      "Span",
}

// name returns the role's PDF name, slash included.
func (r structRole) name() string { return "/" + roleNames[r] }

// structScope is the /Scope of a table's header cell, a fixed set like
// structRole: none, or Column, a cell that heads its column.
type structScope uint8

const (
	scopeNone structScope = iota
	scopeColumn
)

// structElem is one element of the report's logical structure (ISO 32000-1,
// 14.7.2): a heading, a paragraph, a list and its parts, a table and its parts,
// all under one Document. A leaf holds the text runs the layout draws into it;
// a container holds other elements only. The layout builds the elements in
// reading order, each run carries the leaf it belongs to, and the writer turns
// both into the structure tree, the marked-content sequences and the
// ParentTree. Runs move between pages with the elements they point to, so
// measure, keepWhole, moveTail and moveFrom carry the structure with them; a
// measuring document builds a tree of its own, which nothing writes.
type structElem struct {
	role   structRole
	scope  structScope
	parent *structElem
	kids   []*structElem
	// drawn counts the runs the layout has drawn into the element, its empty
	// mark included.
	drawn int
}

// headingRole returns the structure type of a heading of the layout's level:
// H1 to H3, a deeper level drawn as H3, as headingSize draws it.
func headingRole(level int) structRole {
	switch {
	case level <= 1:
		return roleH1
	case level == 2:
		return roleH2
	default:
		return roleH3
	}
}

// addElem returns a new element of role, appended to parent's children.
func addElem(parent *structElem, role structRole) *structElem {
	e := &structElem{role: role, parent: parent}
	parent.kids = append(parent.kids, e)

	return e
}

// container returns the element the layout's blocks are added to: the
// Document, made on first use. A table adds its rows and cells to its own
// element (drawRowLines), a list item to its list (listItem).
func (d *document) container() *structElem {
	if d.structRoot == nil {
		d.structRoot = &structElem{role: roleDocument}
	}

	return d.structRoot
}

// child returns a new element of role under the Document.
func (d *document) child(role structRole) *structElem {
	return addElem(d.container(), role)
}

// span runs draw with its text going into a new Span under the leaf being
// drawn: one visually separate piece of the leaf, such as a fit badge after a
// paragraph's own words, so that a reader never joins it to the text before it
// (PRD #891). Outside a leaf, or for a pagination artifact, it only draws.
//
// Precondition: a Span comes after all of its parent leaf's own text.
// elemDict writes an element's own marked-content sequences before its child
// elements, so the tree's text in tree order equals the content's text in
// content order only if no own text of the leaf is drawn after one of its
// Spans. The tree-text invariant over the goldens and the fuzz inputs catches
// a caller that breaks it.
func (d *document) span(draw func()) {
	if d.leaf == nil || d.artifact {
		draw()

		return
	}

	d.into(addElem(d.leaf, roleSpan), draw)
}

// into runs draw with every text run it draws going into leaf. A leaf that
// draws no run, such as an empty table cell, gets an empty marked-content
// sequence instead, so it is never an empty element of the tree.
func (d *document) into(leaf *structElem, draw func()) {
	saved := d.leaf
	d.leaf = leaf

	draw()

	d.leaf = saved

	if leaf.drawn == 0 {
		d.markEmpty(leaf)
	}
}

// tagged runs draw with its text going into a new leaf of role under the
// current container.
func (d *document) tagged(role structRole, draw func()) {
	d.into(d.child(role), draw)
}

// asArtifact runs draw with every text run it draws marked as a pagination
// artifact: the page header and footer, a heading drawn again on a continued
// page and a table's header row drawn again. It builds no element.
func (d *document) asArtifact(draw func()) {
	saved := d.artifact
	d.artifact = true

	draw()

	d.artifact = saved
}

// listItem returns the label and body of a new list item: in the list the
// previous item went into when nothing else came between them, else in a new
// list. Only the container's last kid is compared to d.list, so any other
// element added in between, a tile row's own list included, ends that list
// and the next item starts a new one.
func (d *document) listItem() (label, body *structElem) {
	parent := d.container()
	if n := len(parent.kids); n == 0 || parent.kids[n-1] != d.list {
		d.list = d.child(roleList)
	}

	item := addElem(d.list, roleListItem)

	return addElem(item, roleLabel), addElem(item, roleListBody)
}

// markEmpty adds an empty marked-content sequence for leaf at the current
// place of the page: it draws nothing and changes no position, so the layout
// does not see it.
func (d *document) markEmpty(leaf *structElem) {
	p := d.page()
	p.runs = append(p.runs, textRun{elem: leaf, empty: true})
	leaf.drawn++
}

// tagRun sets what r belongs to: a pagination artifact, the leaf being drawn,
// or, for a run drawn outside any leaf, a paragraph of its own, so no text is
// ever left out of the tree.
func (d *document) tagRun(r *textRun) {
	switch {
	case d.artifact:
		r.artifact = true

		return
	case d.leaf != nil:
		r.elem = d.leaf
	default:
		r.elem = d.child(roleParagraph)
	}

	r.elem.drawn++
}

// structMark is one marked-content sequence of an element: its page, counted
// from 0, and its MCID on that page.
type structMark struct {
	page, mcid int
}

// structTree is the structure tree as the writer writes it: the object number
// of its root, its elements in reading order (the Document first) with their
// object numbers, each element's marked-content sequences in content order and
// the children it keeps. An element that holds no sequence and keeps no child
// is left out, so the tree never holds an empty element. The maps are only
// looked up, never ranged over, so the bytes never depend on their order.
type structTree struct {
	rootObject int
	root       *structElem
	order      []*structElem
	nums       map[*structElem]int
	marks      map[*structElem][]structMark
	kids       map[*structElem][]*structElem
}

// buildTree returns the tree of the elements the pages mark, marked[page]
// holding the element of each MCID of the page in order, its root object
// numbered rootObject and its elements numbered after it in reading order.
func buildTree(marked [][]*structElem, rootObject int) *structTree {
	t := &structTree{
		rootObject: rootObject,
		nums:       make(map[*structElem]int),
		marks:      make(map[*structElem][]structMark),
		kids:       make(map[*structElem][]*structElem),
	}

	for page, elems := range marked {
		for mcid, e := range elems {
			t.marks[e] = append(t.marks[e], structMark{page: page, mcid: mcid})

			top := e
			for top.parent != nil {
				top = top.parent
			}

			if t.root == nil {
				t.root = top
			} else if top != t.root {
				panic("pdfreport: the pages mark elements of two structure trees: a measuring pass drew into the document")
			}
		}
	}

	if t.root == nil {
		t.root = &structElem{role: roleDocument}
	}

	t.keep(t.root)
	t.number(t.root)

	return t
}

// keep records the children of e that hold a sequence or keep a child
// themselves, and reports whether e does.
func (t *structTree) keep(e *structElem) bool {
	var kept []*structElem

	for _, kid := range e.kids {
		if t.keep(kid) {
			kept = append(kept, kid)
		}
	}

	t.kids[e] = kept

	return len(kept) > 0 || len(t.marks[e]) > 0
}

// number gives e and its kept descendants their object numbers in reading
// order, after the root object and the elements numbered before them.
func (t *structTree) number(e *structElem) {
	t.nums[e] = t.rootObject + 1 + len(t.order)
	t.order = append(t.order, e)

	for _, kid := range t.kids[e] {
		t.number(kid)
	}
}

// pageObject returns the object number of the page of index page.
func pageObject(page int) int { return firstPageObject + 2*page }

// write writes the structure tree root, with the ParentTree as one flat
// number tree keyed by each page's /StructParents (its index), and every
// element.
func (t *structTree) write(f *pdfFile, marked [][]*structElem) {
	var nums strings.Builder

	for page, elems := range marked {
		if page > 0 {
			nums.WriteByte(' ')
		}

		refs := make([]string, 0, len(elems))
		for _, e := range elems {
			refs = append(refs, ref(t.nums[e]))
		}

		nums.WriteString(strconv.Itoa(page) + " [" + strings.Join(refs, " ") + "]")
	}

	f.object(t.rootObject, "<< /Type /StructTreeRoot /K "+ref(t.nums[t.root])+" /ParentTree << /Nums ["+
		nums.String()+"] >> /ParentTreeNextKey "+strconv.Itoa(len(marked))+" >>")

	for _, e := range t.order {
		f.object(t.nums[e], t.elemDict(e))
	}
}

// elemDict returns the dictionary of element e: its type, its parent, the
// scope of a header cell, and its children: its marked-content sequences, each
// an MCID on the element's /Pg page or a marked-content reference to another
// page, then its kept child elements.
func (t *structTree) elemDict(e *structElem) string {
	parent := t.rootObject
	if e.parent != nil {
		parent = t.nums[e.parent]
	}

	dict := "<< /Type /StructElem /S " + e.role.name() + " /P " + ref(parent)

	if e.scope == scopeColumn {
		dict += " /A << /O /Table /Scope /Column >>"
	}

	marks := t.marks[e]
	kids := make([]string, 0, len(marks)+len(t.kids[e]))

	if len(marks) > 0 {
		first := marks[0].page
		dict += " /Pg " + ref(pageObject(first))

		for _, m := range marks {
			if m.page == first {
				kids = append(kids, strconv.Itoa(m.mcid))
			} else {
				kids = append(kids, "<< /Type /MCR /Pg "+ref(pageObject(m.page))+" /MCID "+strconv.Itoa(m.mcid)+" >>")
			}
		}
	}

	for _, kid := range t.kids[e] {
		kids = append(kids, ref(t.nums[kid]))
	}

	return dict + " /K [" + strings.Join(kids, " ") + "] >>"
}
