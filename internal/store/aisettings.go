package store

import "context"

// AISettings adalah layanan AI yang dipakai pengguna. Key tidak pernah dikirim ke browser.
type AISettings struct {
	Provider, BaseURL, Model, Key string
}

func (s *Store) GetAISettings(ctx context.Context, userID string) (a AISettings, err error) {
	var key []byte
	err = translate(s.db.QueryRow(ctx, `SELECT provider, base_url, model, api_key FROM ai_settings WHERE user_id = $1`, userID).
		Scan(&a.Provider, &a.BaseURL, &a.Model, &key))
	if err == nil {
		a.Key, err = s.box.Open(key)
	}
	return a, err
}

func (s *Store) SaveAISettings(ctx context.Context, userID string, a AISettings) error {
	_, err := s.db.Exec(ctx, `INSERT INTO ai_settings (user_id, provider, base_url, model, api_key) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (user_id) DO UPDATE SET provider = $2, base_url = $3, model = $4, api_key = $5`,
		userID, a.Provider, a.BaseURL, a.Model, s.box.Seal(a.Key))
	return err
}

func (s *Store) DeleteAISettings(ctx context.Context, userID string) error {
	_, err := s.db.Exec(ctx, `DELETE FROM ai_settings WHERE user_id = $1`, userID)
	return err
}
