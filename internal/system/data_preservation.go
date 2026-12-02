package system

const dataPreservationPolicy = `Preserve existing data. Never introduce malicious behavior. Deletion of records, schema or user files requires separate, specific authorization. Future cleanup is no permission to delete now. Migrate by copying and validating, retaining the source and existing destination values, with atomic, repeatable writes. Run database tests and migrations only against isolated disposable data. Destructive SQL is forbidden in all changes, including tests, fixtures and docs. Use domain-level stubs or in-memory data. The publisher enforces this rule independently of replies. Review migrations, startup hooks and relevant call chains for data loss even when tests pass.
`
