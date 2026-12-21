# A token is imported with `org/channelUid/tokenUid` (the org is optional).
# The API cannot return the secret and the scopes: they stay null in the state
# until the token is replaced (any `name` change forces replace).
terraform import solidping_agent_token.acme acme/0190f3a2-7c1d-7e3b-9a55-2f4f8a1b6c7d/0190f3a2-7c1d-7e3b-9a55-2f4f8a1b6c7e
