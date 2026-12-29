-- T-18087: add report_required marker to envelopes (approved design: report-required-briefs.md).
-- Existing rows default to 0 (unmarked).
ALTER TABLE envelopes ADD COLUMN report_required INTEGER NOT NULL DEFAULT 0 CHECK (report_required IN (0, 1));
