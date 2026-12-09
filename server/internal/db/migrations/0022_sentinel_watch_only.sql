-- 0022: the automatic AI engineer is removed (owner, 2026-12-03). Sentinel only watches and alerts;
-- an owner may ask for one AI analysis of an incident. Any saved mode that let the AI work by itself
-- goes back to watch. The old run tables (ai_runs, ai_run_events, ai_task_templates,
-- ai_owner_instructions) are left in place untouched so no history is deleted.
UPDATE ai_settings SET mode = 'watch' WHERE mode NOT IN ('paused', 'watch');
