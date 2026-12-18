ALTER TABLE health_metrics ADD COLUMN updated_by INTEGER REFERENCES users(id);
