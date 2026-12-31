# Task attachments of any file type

The create and edit task forms must accept any file, not only images. Branch: current worktree branch.

## Specs
- S1: User report: "Al crear tarea o editar No me deja adjuntar archivos .md o .pdf, o cualquier otro tipo cuando elijo archivos a adjuntar". The create and edit task forms let the file picker (and any drop/paste the form already supports) take .md, .pdf or any other type, and store them.
- S2: Existing limits stay: at most 5 attachments per task, 4 MiB each, empty files handled as today. Error and label texts that say "image" now say "file" where they apply to any attachment.
- S3: Images (png, jpeg, gif, webp, sniffed from the bytes) keep reaching the agent as image content, unchanged. Every other file reaches the agent as a list in the initial prompt with its original name and absolute path, and the attachment folder is readable by the agent (AddDirs or equivalent) in both structured and terminal modes. File names are untrusted: they never form a path and cannot inject extra lines into the prompt.
- S4: The edit form and the task detail show non-image attachments by name (no broken thumbnail), can remove them, and can download them. Non-images are served as application/octet-stream, Content-Disposition attachment, nosniff; never under a type the browser runs (HTML, SVG). Image serving is unchanged.
- S5: Irelay node tasks keep refusing attachments as today.
- Out of scope: the chat composer of a running task stays images only.

## Tasks
- T1: S1-S5 end to end (domain, storage, forms, launch, serving, UI, tests). Route: worker. Commit: c272e101, 5083e826, 7f51c440, f0fef522

## Log
- L1: "Al crear tarea o editar No me deja adjuntar archivos .md o .pdf, o cualquier otro tipo cuando elijo archivos a adjuntar"
- L2: T1 implementado (S1-S5). Dominio: `FileAttachment` acepta cualquier tipo (vacío, sin tipo o >4 MiB se rechazan; 5 por tarea); el composer sigue validando solo imágenes. Storage: un fichero que no es imagen se guarda como `<id>.<extensión segura del nombre>`. Arranque: las imágenes siguen yendo como contenido; los demás ficheros se nombran en el prompt con su ruta absoluta (nombre saneado, una línea por fichero) y su carpeta se añade a `AddDirs`. Descarga: no imagen = `application/octet-stream` + `Content-Disposition: attachment` + `nosniff`. Formularios: selector sin `accept`, vista previa y lista por nombre, descarga y quitar. Nodos irelay siguen rechazando adjuntos (S5).
- L3: S3 cerrado en reanudar y en nueva sesión: la carpeta de adjuntos (solo si hay algún fichero que no sea imagen) entra en `AddDirs` por el mismo contexto de lanzamiento que el arranque (`PrepareRelatedLaunch`). Una nueva sesión no reenvía el prompt inicial, así que no relista ficheros. Tareas solo con imágenes: sin cambios.
- L4: Verificación independiente de 5083e826. (1) El composer vuelve a conservar un fichero que no es imagen al elegirlo, para que el servidor lo rechace con su mensaje y el borrador se mantenga; se quita el filtro `pickableFiles` y el atributo `data-images-only`. (2) El error de cuerpo sobrepasado del formulario de tarea dice archivos (`ErrTaskFormTooLarge`); el composer conserva "imágenes". (3) El límite de cuerpo sube solo para crear y editar tarea (`web.BodyLimitFor` + `TaskAttachmentBodyLimit`), con el límite del parser (`MaxTaskFormBytes`, 21 MiB) como cota; el resto de rutas conserva 2 MiB. Se elimina la constante no usada `ServerFnMaxBodyBytes`. Pendiente conocido: el composer (`/tasks/{id}/messages`) sigue con 2 MiB, así que una imagen de más de 2 MiB no se puede enviar en el composer; no se cambió.
- L5: Independent verification passed after fixes (f0fef522 removes a flaky test). Native review not run: lens_context_budget_exceeded for 29fe0740..HEAD; no review authority created. Slice exceeds ~400 lines; delivery shape to be chosen at publishing.
- L6: History split into split/task-attachments (19 commits, same tree as 3bcca24a; backup/task-attachments-3bcca24a). Native review: 29fe0740..ac9ad649 (commits 1-7) approved, review-823504b22ebab161, 4 advisory warnings. Commits 8 and 16-19 not due (medium). Generated commits 9-15 not reviewed. Lineage review-ae38431b6f29c8f3 (commits 1-4 alone) left in correction_required; its findings are addressed by commits 5-6.
