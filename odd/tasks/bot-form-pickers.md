# Bot form: provider models and server file pickers
Models come from the chosen provider; folders and files are picked, reusing what exists.

## Specs
- S1: "Al crear un nuevo bot, los modelos vienen del proveedor". "Modelo de chat" and "Modelo de embeddings" are selects filled with the models of the selected provider (create and edit form). Changing the provider morphs the list. Decision: "Solo la lista" (no typing). The stored model of an existing bot stays selectable and selected even if the provider no longer lists it or the listing fails; a failed listing shows its error in the form. Sources: openai and anthropic kinds ask the provider's models endpoint; claude-code and codex reuse the catalog logic of agent_settings (shared, no cross-module import).
- S2: "Proveedor de embeddings" offers only providers that support embeddings, plus "Ninguno" ("Filtrar y añadir \"Ninguno\""). With "Ninguno" no embedding model is asked.
- S3: "Directorio asignado" gets a button that opens the folder picker used by workspace registration ("Selector de carpetas"), reused, not copied; web picker browsing the server.
- S4: "Conocimiento del bot": in the bot's knowledge tab the user can add a file or a folder of the server as a knowledge source through the same picker, using the existing ingestion use cases and their limits.
- S5: AGENTS.md applies: hexagonal slices, morph swaps with tests, i18n messages, no full reloads, tests and Playwright e2e.

## Tasks
- T1 (S1, S2, S5): provider model catalog and model selects. Route: worker. Commit: 9fa78b7c, 4237d042
- T2 (S3, S5): shared folder picker, used by workdir. Route: worker. Commit: pending
- T3 (S4, S5): add knowledge file/folder from the UI. Route: worker. Commit: pending

## Log
- L1: "Al crear un nuevo bot, los modelos vienen del proveedor y los ficheros con un asistente, reusando lo que hay ya. Explora y pregunta" (screenshot of the new bot form: Claude Sub as chat and embeddings provider, free-text models, free-text "Directorio asignado").
- L2: Answers: asistente = "Selector de carpetas"; files = "Directorio asignado, Conocimiento del bot"; models = "Solo la lista"; embeddings = "Filtrar y añadir \"Ninguno\"".
- L3: T1 hecho. Los modelos de chat y de embeddings son selects con la lista del proveedor (openai y anthropic por su endpoint de modelos, claude-code por sus alias, codex por su catálogo; el catálogo compartido vive en `internal/core/modelcatalog`). La lista se pide al cargar la página y al cambiar de proveedor, y solo reemplaza su campo por morph. El modelo guardado sigue seleccionable aunque el proveedor no lo liste, y un fallo de la lista se muestra en el formulario. Embeddings ofrece solo los proveedores que los sirven, con "Ninguno" primero; con "Ninguno" no se pide modelo de embeddings. Los embeddings listan los modelos cuyo id contiene "embed".
- L4: "sube la versión a 0.58.14 cuando termines". T1 approved by native review (review-a1d0f1a69e602785); non-blocking warnings left: no retry on failed listing, shared singleflight context, list reload after save untested.
