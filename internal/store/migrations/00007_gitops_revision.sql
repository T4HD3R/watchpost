-- +goose Up
CREATE TABLE config_revision(id INTEGER PRIMARY KEY CHECK(id=1),revision INTEGER NOT NULL);
INSERT INTO config_revision VALUES(1,1);
-- +goose StatementBegin
CREATE TRIGGER gitops_watch_sources_ins AFTER INSERT ON watch_sources BEGIN UPDATE config_revision SET revision=revision+1 WHERE id=1; END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER gitops_watch_sources_del AFTER DELETE ON watch_sources BEGIN UPDATE config_revision SET revision=revision+1 WHERE id=1; END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER gitops_watch_sources_upd AFTER UPDATE OF name,path,recursive,include_globs_json,exclude_globs_json,events_json,ignore_hidden,settle_seconds,enabled ON watch_sources BEGIN UPDATE config_revision SET revision=revision+1 WHERE id=1; END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER gitops_channels_ins AFTER INSERT ON channels BEGIN UPDATE config_revision SET revision=revision+1 WHERE id=1; END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER gitops_channels_del AFTER DELETE ON channels BEGIN UPDATE config_revision SET revision=revision+1 WHERE id=1; END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER gitops_channels_upd AFTER UPDATE OF name,category,driver,enabled,is_default,config_json,rate_limit_per_minute ON channels BEGIN UPDATE config_revision SET revision=revision+1 WHERE id=1; END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER gitops_content_templates_ins AFTER INSERT ON content_templates BEGIN UPDATE config_revision SET revision=revision+1 WHERE id=1; END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER gitops_content_templates_del AFTER DELETE ON content_templates BEGIN UPDATE config_revision SET revision=revision+1 WHERE id=1; END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER gitops_content_templates_upd AFTER UPDATE OF key,name,category,mode,theme,subject_tpl,blocks_json,markdown_tpl,html_tpl,text_tpl,format_config_json,enabled ON content_templates BEGIN UPDATE config_revision SET revision=revision+1 WHERE id=1; END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER gitops_rules_ins AFTER INSERT ON rules BEGIN UPDATE config_revision SET revision=revision+1 WHERE id=1; END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER gitops_rules_del AFTER DELETE ON rules BEGIN UPDATE config_revision SET revision=revision+1 WHERE id=1; END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER gitops_rules_upd AFTER UPDATE OF name,description,enabled,trigger_kind,watch_source_id,path_pattern,cron_expression,timezone,variables_json,priority,auto_pause_enabled,auto_pause_threshold ON rules BEGIN UPDATE config_revision SET revision=revision+1 WHERE id=1; END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER gitops_rule_actions_ins AFTER INSERT ON rule_actions BEGIN UPDATE config_revision SET revision=revision+1 WHERE id=1; END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER gitops_rule_actions_del AFTER DELETE ON rule_actions BEGIN UPDATE config_revision SET revision=revision+1 WHERE id=1; END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER gitops_rule_actions_upd AFTER UPDATE OF rule_id,position,name,enabled,channel_id,fallback_channel_id,template_id,target_config_json,attachment_rules_json,retry_policy_json ON rule_actions BEGIN UPDATE config_revision SET revision=revision+1 WHERE id=1; END;
-- +goose StatementEnd
-- +goose Down
DROP TRIGGER gitops_watch_sources_ins;
DROP TRIGGER gitops_watch_sources_del;
DROP TRIGGER gitops_watch_sources_upd;
DROP TRIGGER gitops_channels_ins;
DROP TRIGGER gitops_channels_del;
DROP TRIGGER gitops_channels_upd;
DROP TRIGGER gitops_content_templates_ins;
DROP TRIGGER gitops_content_templates_del;
DROP TRIGGER gitops_content_templates_upd;
DROP TRIGGER gitops_rules_ins;
DROP TRIGGER gitops_rules_del;
DROP TRIGGER gitops_rules_upd;
DROP TRIGGER gitops_rule_actions_ins;
DROP TRIGGER gitops_rule_actions_del;
DROP TRIGGER gitops_rule_actions_upd;
DROP TABLE config_revision;
