-- HyperLocall — 0041 Stage 1 clean-up: the application Garage and the photo-to-3D pipeline are
-- retired. Nothing else references these tables (only the garage tables reference each other).
-- The WebP picture pipeline (320 px and 1080 px) is untouched.
DROP TABLE IF EXISTS garage_preview_tokens;
DROP TABLE IF EXISTS garage_screens;
DROP TABLE IF EXISTS garage_apps;

DROP TABLE IF EXISTS media3d_jobs;
