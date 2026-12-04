package webapp

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/classical"
	"github.com/stretchr/testify/require"
)

// catalogClassicalSession serves a Catalog over the given Classical definitions.
func catalogClassicalSession(t *testing.T, definitions []classical.Definition) (http.Handler, []*http.Cookie) {
	t.Helper()
	catalog, err := classical.NewCatalog(append(legacyClassicalTombstones(), definitions...))
	require.NoError(t, err)
	h, cookies, _, _ := readingFixtureSessionWith(t, func(services *Services) {
		services.Classical = catalog
	})
	return h, cookies
}

func TestCatalogClassicalSectionPages(t *testing.T) {
	t.Parallel()
	var definitions []classical.Definition
	for i := range 14 {
		key := fmt.Sprintf("work-%02d", i)
		definitions = append(definitions, catalogFixtureDefinition(key, key, fmt.Sprintf("Title %02d", i), "Author", "Τίτλος", key+"-edition", "1.1.1", "1.1.10", nil, 1, 500, false, false))
	}
	h, cookies := catalogClassicalSession(t, definitions)

	body := catalogPage(t, h, cookies, "/catalogs?language=&page_classical=2").Body.String()
	require.Contains(t, body, "Title 13")
	require.NotContains(t, body, "Title 00")
}

func TestCatalogCardsOrderByTitleThenAuthor(t *testing.T) {
	t.Parallel()
	definitions := []classical.Definition{
		catalogFixtureDefinition("same-z", "same-z", "Same", "Zeta", "Τίτλος", "same-z-edition", "1.1.1", "1.1.10", nil, 1, 500, false, false),
		catalogFixtureDefinition("same-a", "same-a", "Same", "Alpha", "Τίτλος", "same-a-edition", "1.1.1", "1.1.10", nil, 1, 500, false, false),
	}
	h, cookies := catalogClassicalSession(t, definitions)
	body := catalogPage(t, h, cookies, "/catalogs?language=").Body.String()

	alpha, zeta := strings.Index(body, "Alpha"), strings.Index(body, "Zeta")
	require.Positive(t, alpha)
	require.Less(t, alpha, zeta)
}

func TestCatalogLanguageOptionsKeepARequestedLanguageVisible(t *testing.T) {
	t.Parallel()
	options := catalogLanguageOptions("xx", []string{"grc", "la"})
	labels := map[string]string{}
	for _, option := range options {
		labels[option.Value] = option.Label
	}
	t.Run("All languages", func(t *testing.T) {
		require.Equal(t, "All languages", labels[""])
	})
	t.Run("Ancient Greek", func(t *testing.T) {
		require.Equal(t, "Ancient Greek", labels["grc"])
	})
	t.Run("Latin", func(t *testing.T) {
		require.Equal(t, "Latin", labels["la"])
	})
	t.Run("the requested language", func(t *testing.T) {
		require.Equal(t, "xx", labels["xx"])
	})
}
