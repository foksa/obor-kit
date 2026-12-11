# Upgrading an obor project from v0.54 to v0.55

## v0.55.0 (subagents per role, briefs that wait for background work, agy prompts)

From v0.54.0. Nothing to change in a project's config.

```sh
# After updating the kit, in each project's main checkout:
obor serve restart
```

- **Subagents keep their old defaults** until you set `agents.roles.<role>.subagents`. Setting it for a built-in role
  in object form: a model-bearing role needs its model in the same object (`"reviewer": {"model": "opus", "subagents":
  false}`), or validate fails; the worker's and drive agent's rows take `subagents` alone.
- **OpenCode workers lose their subagent tool** (it was never meant to be there). To give it back for a role:
  `"subagents": true` on that role.
- **agy:** subagents need agy 1.5.29 or later (it sends `rootConversationId` and `ANTIGRAVITY_ROOT_CONVERSATION_ID`);
  an older agy keeps `invoke_subagent` denied. An agy agent that runs across the upgrade gets obor's lines only after
  its next prompt or `obor` command (its v0.54 inbox record is refused once); an agy lead left idle: type anything.
- **A project stopped before v0.55** is still off obor's project list, so its sessions are not deleted: run
  `obor start` then `obor stop` in it once to list it again and delete them.
