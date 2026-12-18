-- Retire the agent-policy runtime isolation profile: project.yaml execution.sandbox
-- is now the single authority for the per-attempt sandbox profile. The redundant
-- project_agent_policies.isolation_profile column is removed and no longer read or written.
ALTER TABLE project_agent_policies
    DROP COLUMN isolation_profile;
