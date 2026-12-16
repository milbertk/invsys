package blhaciendasign

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
)

// Canonical XML 1.0 (http://www.w3.org/TR/2001/REC-xml-c14n-20010315,
// inclusive, without comments) of the documents invsys signs (invsys #24,
// 2026-12-03).
//
// The signature digests the canonical form of three things: the whole
// document without the signature (Reference URI=""), the KeyInfo and the
// SignedProperties (Reference URI="#Id"); and the RSA signature is made over
// the canonical SignedInfo. A part of the document keeps every namespace in
// scope on its first element: that is why the canonical SignedInfo carries
// xmlns="https://cdn.comprobanteselectronicos.go.cr/xml-schemas/v4.4/..."
// (the classic mistake that makes Hacienda reject the signature).
//
// Only what an electronic document can contain is accepted: elements,
// attributes, text and the XML declaration. A DOCTYPE or a processing
// instruction is refused; comments are dropped (c14n without comments).
// The results are checked in the tests against libxml2 (xmllint --c14n).

const xmlNamespace = "http://www.w3.org/XML/1998/namespace"

// c14nTarget says which part of the document is written.
type c14nTarget struct {
	// id: write only the element with this Id attribute and its content
	// ("" = the whole document).
	id string
	// signedInfo: write only the first ds:SignedInfo (signatures without an
	// Id on it can be verified too).
	signedInfo bool
	// skipSignature: the whole document without the ds:Signature that is a
	// child of the root element (transform enveloped-signature).
	skipSignature bool
}

// partial says the target is one element (not the whole document).
func (t c14nTarget) partial() bool { return t.id != "" || t.signedInfo }

// nsScope is the namespaces in scope of one element: prefix -> URI ("" =
// default namespace; an empty URI = no default namespace).
type nsScope map[string]string

func (s nsScope) with(decls []xml.Attr) nsScope {
	if len(decls) == 0 {
		return s
	}
	next := make(nsScope, len(s)+len(decls))
	for k, v := range s {
		next[k] = v
	}
	for _, a := range decls {
		if a.Name.Space == "xmlns" {
			next[a.Name.Local] = a.Value
		} else {
			next[""] = a.Value
		}
	}
	return next
}

type c14nFrame struct {
	name    string  // qualified name as written (prefix:local)
	scope   nsScope // namespaces in scope of this element
	written nsScope // namespaces in scope of the nearest written element (nil = none)
	output  bool    // this element is written
	skip    bool    // this element is the skipped signature
}

func isNSDecl(a xml.Attr) bool {
	return a.Name.Space == "xmlns" || (a.Name.Space == "" && a.Name.Local == "xmlns")
}

func qualified(n xml.Name) string {
	if n.Space == "" {
		return n.Local
	}
	return n.Space + ":" + n.Local
}

// canonicalize returns the canonical form of the document or of one part.
func canonicalize(data []byte, target c14nTarget) ([]byte, error) {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	decoder.Strict = true
	var out bytes.Buffer
	stack := []c14nFrame{}
	root := nsScope{"": ""}
	found := false
	rootSeen := false

	for {
		token, err := decoder.RawToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("invalid XML: %w", err)
		}
		switch t := token.(type) {
		case xml.ProcInst:
			if t.Target == "xml" && !rootSeen && len(stack) == 0 {
				continue // XML declaration: not part of the canonical form
			}
			return nil, errors.New("invalid XML: processing instructions are not allowed")
		case xml.Directive:
			return nil, errors.New("invalid XML: a DOCTYPE is not allowed")
		case xml.Comment:
			continue
		case xml.CharData:
			if len(stack) == 0 {
				if len(bytes.TrimSpace(t)) > 0 {
					return nil, errors.New("invalid XML: text outside the root element")
				}
				continue
			}
			if top := stack[len(stack)-1]; top.output {
				writeText(&out, string(t))
			}
		case xml.StartElement:
			if len(stack) == 0 {
				if rootSeen {
					return nil, errors.New("invalid XML: more than one root element")
				}
				rootSeen = true
			}
			parentScope, parentWritten, parentOutput, parentSkip := root, nsScope(nil), !target.partial(), false
			if len(stack) > 0 {
				top := stack[len(stack)-1]
				parentScope, parentOutput, parentSkip = top.scope, top.output, top.skip
				if top.output {
					parentWritten = top.scope
				} else {
					parentWritten = top.written
				}
			}
			decls := []xml.Attr{}
			attrs := []xml.Attr{}
			for _, a := range t.Attr {
				if isNSDecl(a) {
					decls = append(decls, a)
				} else {
					attrs = append(attrs, a)
				}
			}
			frame := c14nFrame{name: qualified(t.Name), scope: parentScope.with(decls), skip: parentSkip}
			switch {
			case parentSkip:
				frame.output = false
			case target.skipSignature && len(stack) == 1 && t.Name.Local == "Signature" &&
				frame.scope[t.Name.Space] == dsNamespace:
				frame.skip = true
				frame.output = false
			case parentOutput:
				frame.output = true
			case !found && ((target.id != "" && attrValue(attrs, "Id") == target.id) ||
				(target.signedInfo && t.Name.Local == "SignedInfo" && frame.scope[t.Name.Space] == dsNamespace)):
				frame.output = true
				found = true
				parentWritten = nil // the first written element: every namespace in scope
			}
			frame.written = parentWritten
			if frame.output {
				if err := writeStart(&out, frame, attrs, parentWritten); err != nil {
					return nil, err
				}
			}
			stack = append(stack, frame)
		case xml.EndElement:
			if len(stack) == 0 {
				return nil, errors.New("invalid XML: unexpected end element")
			}
			top := stack[len(stack)-1]
			if top.name != qualified(t.Name) {
				return nil, fmt.Errorf("invalid XML: </%s> closes <%s>", qualified(t.Name), top.name)
			}
			if top.output {
				out.WriteString("</" + top.name + ">")
			}
			stack = stack[:len(stack)-1]
		}
	}
	if len(stack) != 0 || !rootSeen {
		return nil, errors.New("invalid XML: the document is not complete")
	}
	if target.partial() && !found {
		if target.signedInfo {
			return nil, errors.New("invalid XML: no ds:SignedInfo")
		}
		return nil, fmt.Errorf("invalid XML: no element with Id %q", target.id)
	}
	return out.Bytes(), nil
}

func attrValue(attrs []xml.Attr, local string) string {
	for _, a := range attrs {
		if a.Name.Space == "" && a.Name.Local == local {
			return a.Value
		}
	}
	return ""
}

// writeStart writes the start tag: the namespace declarations that are new
// compared with the nearest written ancestor (all of them for the first
// written element), then the attributes, both in canonical order.
func writeStart(out *bytes.Buffer, frame c14nFrame, attrs []xml.Attr, written nsScope) error {
	out.WriteString("<" + frame.name)

	prefixes := make([]string, 0, len(frame.scope))
	for prefix := range frame.scope {
		prefixes = append(prefixes, prefix)
	}
	sort.Strings(prefixes) // the default namespace ("") first
	for _, prefix := range prefixes {
		uri := frame.scope[prefix]
		if prefix == "xml" {
			continue
		}
		if prefix == "" {
			// xmlns="" only when it removes a default namespace written above.
			before := ""
			if written != nil {
				before = written[""]
			}
			if uri == before {
				continue
			}
			out.WriteString(` xmlns="`)
			writeAttrValue(out, uri)
			out.WriteString(`"`)
			continue
		}
		if written != nil {
			if before, ok := written[prefix]; ok && before == uri {
				continue
			}
		}
		out.WriteString(" xmlns:" + prefix + `="`)
		writeAttrValue(out, uri)
		out.WriteString(`"`)
	}

	type attr struct {
		space, local, name, value string
	}
	list := make([]attr, 0, len(attrs))
	for _, a := range attrs {
		space := ""
		if a.Name.Space != "" {
			if a.Name.Space == "xml" {
				space = xmlNamespace
			} else {
				uri, ok := frame.scope[a.Name.Space]
				if !ok || uri == "" {
					return fmt.Errorf("invalid XML: undeclared prefix %q", a.Name.Space)
				}
				space = uri
			}
		}
		list = append(list, attr{space: space, local: a.Name.Local, name: qualified(a.Name), value: a.Value})
	}
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].space != list[j].space {
			return list[i].space < list[j].space
		}
		return list[i].local < list[j].local
	})
	for _, a := range list {
		out.WriteString(" " + a.name + `="`)
		writeAttrValue(out, a.value)
		out.WriteString(`"`)
	}
	out.WriteString(">")
	return nil
}

var (
	textEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", "\r", "&#xD;")
	attrEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", `"`, "&quot;", "\t", "&#x9;", "\n", "&#xA;", "\r", "&#xD;")
)

func writeText(out *bytes.Buffer, value string) {
	_, _ = textEscaper.WriteString(out, value)
}

func writeAttrValue(out *bytes.Buffer, value string) {
	_, _ = attrEscaper.WriteString(out, value)
}
