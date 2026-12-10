package persistence

import (
	"context"
	"strings"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

func (s *PostgresStore) PutSupportedLanguage(ctx context.Context, language, name string) (v domain.SupportedLanguage, err error) {
	language = canonicalization.NormalizeLanguage(language)
	name = strings.TrimSpace(name)
	if name == "" {
		name = language
	}
	row, err := s.queries().PutSupportedLanguage(ctx, sqlcgen.PutSupportedLanguageParams{Language: language, DisplayName: name})
	if err != nil {
		return v, err
	}
	return domain.SupportedLanguage{Language: row.Language, DisplayName: row.DisplayName, CreatedAt: row.CreatedAt}, nil
}

func (s *PostgresStore) SyncSupportedLanguages(ctx context.Context, languages []domain.SupportedLanguage) error {
	for _, language := range languages {
		language.Language = canonicalization.NormalizeLanguage(language.Language)
		if language.Language == "" {
			continue
		}
		if strings.TrimSpace(language.DisplayName) == "" {
			if err := s.queries().PutSupportedLanguageOrIgnore(ctx, language.Language); err != nil {
				return err
			}
			continue
		}
		if _, err := s.PutSupportedLanguage(ctx, language.Language, language.DisplayName); err != nil {
			return err
		}
	}
	return nil
}

func (s *PostgresStore) ListSupportedLanguages(ctx context.Context) ([]domain.SupportedLanguage, error) {
	rows, err := s.queries().ListSupportedLanguages(ctx)
	if err != nil {
		return nil, err
	}
	var out []domain.SupportedLanguage
	for _, row := range rows {
		out = append(out, domain.SupportedLanguage{Language: row.Language, DisplayName: row.DisplayName, CreatedAt: row.CreatedAt})
	}
	return out, nil
}
