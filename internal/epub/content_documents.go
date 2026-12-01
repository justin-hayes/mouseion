package epub

import "path"

// ContentDocuments returns the content documents of the package spine that
// extraction reads, keyed by their cleaned container path. Non-linear items,
// the navigation document, non-XHTML items and resources outside the spine are
// omitted. A document with no extractable text is still returned: callers
// comparing two containers need every document the extraction walks, not only
// the ones that become units.
func ContentDocuments(data []byte) (map[string][]byte, error) {
	files, err := openEPUB(data)
	if err != nil {
		return nil, err
	}
	pkg, opfPath, err := readPackage(files)
	if err != nil {
		return nil, err
	}
	items, err := indexManifest(pkg.Manifest)
	if err != nil {
		return nil, err
	}
	base := path.Dir(opfPath)
	documents := make(map[string][]byte, len(pkg.Spine))
	for _, ref := range pkg.Spine {
		_, name, include, err := contentDocument(items, base, ref)
		if err != nil {
			return nil, err
		}
		if !include {
			continue
		}
		file := files[name]
		if file == nil {
			return nil, invalid("missing spine document "+name, nil)
		}
		document, err := readFile(file)
		if err != nil {
			return nil, invalid("read spine document "+name, err)
		}
		documents[name] = document
	}
	return documents, nil
}
