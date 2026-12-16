# ADR-0029: Targets TUF no ejecutables para medios de rescate

- Estado: Propuesta técnica; la implementación operativa está bloqueada hasta la aceptación de M1.4 (#5).
- Fecha: 2026-12-16
- Relacionada: ADR-0015, ADR-0017, ADR-0019, ADR-0020, ADR-0023; Issues #5, #121, #136 y #148.
- Alcance: autenticación de metadata para ISOs e imágenes arrancables. No autoriza adquisición, importación, escritura USB ni ejecución.

## Contexto

El contrato `artifact.Descriptor` modela ejecutables instalados, limita su tamaño a 512 MiB y exige una plataforma compatible con el host. El resolver de `artifact` administra archivos privados y revalida identidad de archivo. Son supuestos válidos para Tool Packs, pero no para una ISO de varios GiB cuya arquitectura de arranque puede diferir de la PC del técnico.

Un medio arrancable tampoco debe convertirse en un ejecutable que SOPTRAZ entregue a un runner. Se necesita compartir la autoridad TUF sin mezclar medios, ejecutables, instalación ni ejecución.

## Alternativas

1. **Reutilizar artifact v1 y aumentar su límite:** descartada. Mezclaría plataforma anfitriona con arquitectura de arranque, alteraría el contrato de ejecutables y ampliaría el resolver sensible a filesystem para otro dominio.
2. **Confiar en el checksum upstream como catálogo:** descartada. Un hash publicado por el mismo canal que el ISO no autentica al publicador ni ofrece rotación, expiración, delegación o protección anti-rollback.
3. **Crear un segundo formato de firma para medios:** descartada. Duplicaría bootstrap, rotación, expiración y política de claves que TUF ya resuelve.
4. **Targets de medios separados bajo el mismo repositorio TUF y una delegación dedicada:** seleccionada como arquitectura propuesta. Conserva un solo protocolo y separa el tipo de evidencia y la política de tamaño.

## Decisión propuesta

### 1. Dos targets TUF distintos y una relación explícita

Cada release de medio tendrá dos targets dentro de la misma generación TUF:

- **Target de manifiesto:** `rescue/media/manifests/<media-id>/<version>.json`. Contendrá `rescue-media-manifest` v1 y tendrá longitud y hashes firmados por TUF.
- **Target de imagen:** `rescue/media/images/<source>/<asset>`. Su metadata TUF firmada describirá la longitud y el conjunto de hashes de los bytes de la ISO/WIM/imagen.

La metadata firmada del target de imagen incluirá un sobre `custom` tipado que enlace `manifestPath`, `mediaId`, `version` y `schemaVersion`. El manifiesto deberá apuntar al `targetPath` exacto de la imagen. El verificador exigirá coincidencia bidireccional de identidad y ruta, resolviendo ambos targets desde **la misma generación y la misma política de delegaciones**.

El manifiesto no podrá elegir repositorio, root, generación, rol o clave confiable. La publicación usará un rol delegado de privilegio mínimo para medios (por ejemplo, `rescue-media`); su nombre y patrones de rutas estarán fijados por configuración confiable de SOPTRAZ.

### 2. Reutilizar TUF; separar los tipos de evidencia

La implementación reutilizará go-tuf, el trust anchor independiente, la generación SQLite, el replay criptográfico, el recorrido de delegaciones, la exclusión mutua del repositorio, la política temporal y el high-water existentes.

El límite actual es concreto: `OfflineCatalogVerifier.VerifyDescriptor` valida `artifact.Descriptor` y lo enlaza al contrato de ejecutables. R2b requerirá extraer una primitiva interna común para resolver/verificar targets y conservar validadores de dominio separados. No se duplicará el replay TUF ni se permitirá que el verificador de ejecutables acepte un manifiesto de medios.

El resultado será un valor opaco independiente, por ejemplo `VerifiedRescueMediaTarget`, con identidad de repositorio, generación, root y revisión temporal, más evidencia de metadata para manifiesto e imagen. No tendrá conversión a `OfflineVerifiedArtifact`, `artifact.ResolvedArtifact`, token del supervisor ni capacidad de ejecución. Su estado deberá indicar **metadata autenticada; bytes no adquiridos/no verificados**.

### 3. Política de tamaño y hashes propia de medios

- El máximo de imagen será una política de producto confiable, acotada y versionada en SOPTRAZ. Nunca se tomará del manifiesto, de un checksum upstream ni de una solicitud de IA.
- No se amplía `DefaultMaxArtifactBytes` ni se cambia artifact v1 para acomodar ISOs.
- La longitud debe ser positiva, no superar el máximo de medios y coincidir exactamente con la longitud declarada por TUF.
- Se conservarán todos los hashes firmados admitidos por la implementación. La etapa futura que disponga de bytes los calculará incrementalmente y comparará el conjunto completo; no reducirá silenciosamente a SHA-256 ni cargará varios GiB en memoria.
- Metadata incompleta, expirada, no delegada, con ruta ambigua, tamaño fuera de política o vínculo manifiesto/imagen inconsistente bloqueará el medio.

R2b validará metadata firmada y límites declarados. Sin leer los bytes, no puede afirmar que una copia local sea íntegra.

### 4. Seguridad de rutas y decodificación

Ambos targets deberán ser relativos, canónicos, usar separador `/` y estar confinados a `rescue/media/`, con reglas multiplataforma equivalentes a las existentes. Se rechazarán traversal, segmentos vacíos, rutas absolutas, separadores alternativos y nombres reservados de Windows.

El `custom` TUF se decodificará con contrato estricto, límites explícitos y rechazo de claves desconocidas o duplicadas. La relación se verificará contra los targets realmente resueltos y autenticados; no se confiará en nombres de archivo, texto libre ni campos aportados por UI/IA.

### 5. Estados de confianza que no deben fusionarse

1. **Contrato R2a:** estructura y semántica del manifiesto.
2. **TUF R2b:** autenticidad/vigencia de metadata, identidad del rol, ruta, longitud y hashes declarados.
3. **Bytes del medio:** comparación de bytes reales con todos los hashes y longitud TUF; etapa posterior.
4. **Upstream R2c:** checksum publicado y/o firma del proyecto, según el formato y clave realmente admitidos. URL o fingerprint declarados no prueban una firma válida.
5. **Licencia:** revisión del permiso de uso/distribución por release y por componente.
6. **Compatibilidad:** pruebas en hardware real de arquitectura, firmware, Secure Boot, controladores y arranque.

TUF no convierte una licencia en permiso de redistribución; una firma upstream tampoco sustituye el root TUF de SOPTRAZ.

### 6. Puerta de entrada: M1.4

No se implementará ni habilitará confianza operativa de R2b hasta que Issue #5 esté aceptado y sus criterios estén satisfechos, en particular:

- root de producción provisionado por canal independiente verificado; sin TOFU ni root generado solo para pruebas;
- política de threshold, custodios, rotación, revocación y recuperación ante compromiso;
- testigos de tiempo confiable realmente independientes, frescura/incertidumbre medida e interoperabilidad revisada;
- replay, delegaciones, expiración, rollback y high-water conectados mediante APIs soportadas al composition root;
- pruebas de persistencia/crash y revisión de seguridad independiente.

Cada verificación offline seguirá exigiendo un `FreshBatch` válido de un solo uso y la política aceptada. No se sustituye por reloj local, timestamp SQLite, hora de metadata ni una observación histórica. La falta de evidencia temporal falla cerrada.

### 7. No objetivos de R2b

Quedan fuera HTTP/DNS de adquisición, descarga, importación/materialización de ISOs, verificación de firma upstream, extracción, creación/formateo/escritura USB, particionado, montaje privilegiado, ejecución de herramientas, arranque desde medios y reparación de discos. R2c y R3 necesitarán revisiones separadas.

## Pruebas de aceptación propuestas

- Manifiesto e imagen existen en la misma generación; se rechaza un target ausente, cruzado entre generaciones o servido por un rol no autorizado.
- `custom.manifestPath`, `mediaId`, `version` y `schemaVersion` coinciden con el target de manifiesto y su contenido autenticado.
- Las rutas quedan bajo prefijos aprobados y superan casos adversariales de traversal y normalización multiplataforma.
- JSON/`custom` duplicados, desconocidos, mal tipados o excesivos son rechazados.
- Metadata expirada o en igualdad con la referencia temporal, retrocedida, incompleta o sin `FreshBatch` admitido es rechazada.
- Longitud cero, desbordamiento, máximo excedido y discrepancias de tamaño se rechazan.
- Los hashes TUF reconocidos se conservan íntegros; los tests futuros de bytes cubren stream truncado, excesivo, digest incorrecto y cancelación.
- La evidencia de medios no puede convertirse a artefactos ejecutables ni autorizar acciones del supervisor.
- Las pruebas R2b no hacen red, no descargan targets ni escriben dispositivos.

## Consecuencias

- Los medios comparten la autoridad TUF y su defensa anti-rollback sin heredar los supuestos de los ejecutables.
- El catálogo distingue metadata firmada, bytes verificados, firma upstream, licencia y compatibilidad física.
- Se requiere un refactor interno para reutilizar replay sin acoplarlo a `artifact.Descriptor`.
- El bloqueo M1.4 es deliberado: sin provisión externa verificable de confianza no puede resolverse agregando código o fixtures al repositorio.
