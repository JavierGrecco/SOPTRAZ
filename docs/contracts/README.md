# Contratos ejecutables de SOPTRAZ

Los contratos externos usan JSON Schema Draft 2020-12. El runtime Go valida los documentos contra esquemas embebidos; no descarga esquemas remotos.

## Tipos iniciales

| Tipo de CLI | Esquema | Finalidad |
|---|---|---|
| manifest | module-manifest.schema.json | Identidad, versión, plataformas, capacidades, permisos, dependencias, licencia e integridad del módulo |
| action | action-definition.schema.json | Definición de una acción, límites de riesgo, privilegios, efectos, verificación y rollback |
| intervention | intervention.schema.json | Registro portable de una intervención técnica |
| event | intervention-event.schema.json | Evento ordenado y correlacionable de la intervención |
| checkpoint | audit-checkpoint.schema.json | Cabeza firmada del ledger de auditoría de una intervención |
| artifact | artifact-descriptor.schema.json | Descriptor v1 de artefacto: plataforma, ruta, versión, tamaño, SHA-256, licencia y procedencia declarada |
| bcd-boot-partition-map | bcd-boot-partition-map.schema.json | Correlación read-only independiente de `Device` y `OSDevice` con GUID GPT del inventario físico |

Los esquemas están en `internal/contracts/schemas/`; ejemplos verificables, en `examples/contracts/`.

## Validar desde la CLI

~~~sh
soptraz validate bcd-boot-partition-map examples/contracts/bcd-boot-partition-map.example.json
soptraz validate manifest examples/contracts/module-manifest.example.json
soptraz validate action examples/contracts/action-definition.example.json
soptraz validate intervention examples/contracts/intervention.example.json
soptraz validate event examples/contracts/intervention-event.example.json
soptraz validate checkpoint examples/contracts/audit-checkpoint.example.json
soptraz validate artifact examples/contracts/artifact-descriptor.example.json
soptraz validate tool-pack examples/contracts/tool-pack-manifest.example.json
~~~

El comando es de solo lectura. Código de salida: 0 documento válido; 1 archivo ausente, JSON inválido o contrato inválido; 2 argumentos incorrectos.

El límite inicial es de 1 MiB por documento. Solo se aceptan tipos incorporados. No se descargan esquemas remotos. Cada descriptor limita el binario a 512 MiB y declara `sizeBytes`; el resolver exige igualdad exacta con los bytes leídos y comprueba SHA-256.

## Reglas estructurales

- Se rechazan propiedades desconocidas en objetos cerrados.
- Los módulos `stable` requieren una firma de artefacto declarada además de SHA-256. Algoritmos admitidos: `ed25519` y `ecdsa-p256-sha256`; el esquema no sustituye la verificación criptográfica ni la confianza en la clave.
- Las acciones de riesgo `high` o `critical` requieren aprobación.
- Las acciones `critical` requieren también privilegios administrativos.
- Efectos destructivos (borrar datos, escribir firmware o arranque) exigen riesgo crítico, administrador y aprobación.
- La instalación de drivers exige riesgo alto/crítico, administrador y aprobación.
- Los esquemas de entrada/salida de cada acción se compilan como JSON Schema y no pueden resolver referencias externas.
- Fechas e identificadores se validan como date-time y UUID.

El manifiesto `tool-pack` verifica referencias locales entre assets y perfiles: cada herramienta declara binario, licencia, SBOM y perfiles existentes; una licencia que contiene `GPL-` exige al menos un asset de fuente correspondiente. También rechaza IDs/targets duplicados y rutas absolutas, traversal o nombres de dispositivo Windows. El manifiesto no autentica por sí solo los binarios: cada target y su procedencia deben verificarse contra metadata TUF confiable antes de importar el paquete.

La validación estructural no sustituye la autorización en tiempo de ejecución, la comprobación criptográfica de firmas, la verificación de hashes de artefactos ni la evaluación semántica del activo. `soptraz validate artifact` valida el JSON Schema; el resolver añade las comprobaciones de ruta portable, traversal/symlinks, plataforma real y tamaño/hash exactos. `sourceUri` y SHA-256 no autentican al publicador: sigue pendiente un catálogo firmado o una política de confianza independiente. `soptraz validate checkpoint` valida solo el esquema; la verificación criptográfica requiere `VerifyCheckpointWithTrustStore` y una clave obtenida por canal independiente.

## Eventos de auditoría

El esquema de evento define el formato serializado. La secuencia, el enlace previousHash y el hash se asignan en el store al anexar el evento. La canonicalización y el algoritmo de la versión 1.0.0 se describen en [Modelo de auditoría](../architecture/audit-model.md).

La validación del JSON no sustituye `audit.Store.Verify`: un evento estructuralmente válido puede formar parte de una cadena rota.

## Versionado

La versión del contrato (`schemaVersion`) se separa de la versión del módulo/acción. Cambios incompatibles requieren una nueva versión de esquema y migración. No se modifica silenciosamente un esquema publicado.
