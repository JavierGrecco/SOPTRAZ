# Field Rescue — contrato y catálogo de medios (R2a)

**Estado:** R2a implementada; CI general **7/7** y Desktop **4/4** se aprobaron en `c3e6afd` y la cabeza posterior `32dc8f7` volvió a validar toda la rama (2026-12-17 UTC / 2026-12-16 local). La validación cubre contrato, esquema, lógica y pruebas automatizadas; no sustituye pruebas con medios reales, revisión jurídica de licencias ni ensayos de arranque. No hay adquisición de ISO, verificación ejecutable de firmas upstream, importación TUF específica para medios, descarga, escritura USB ni aprobación general de licencias.

## Por qué existe un contrato separado

El descriptor artifact v1 modela un artefacto instalado y ejecutable: exige una combinación de plataforma para resolverlo en el host y limita el tamaño a 512 MiB. El manifiesto de Tool Packs describe herramientas y perfiles de proceso. Ninguno describe correctamente una ISO de varios GiB que arranca una arquitectura/firmware distintos del equipo que la prepara.

Por eso los medios arrancables usan rescue-media-manifest v1, sin reutilizar el contrato de ejecutables ni el catálogo de Tool Packs.

## Qué contiene el contrato

- Identidad y versión del registro de medio; tipo de imagen o entorno.
- Proyecto upstream, release, versión, nombre de asset y URL HTTPS exacta.
- Ruta del target de imagen bajo `rescue/media/images/<source>/<asset>`; los manifiestos TUF viven por separado bajo `rescue/media/manifests/`.
- Sistemas objetivo, arquitecturas de arranque, UEFI/Legacy/Apple Startup Manager/OEM preboot, estado de Secure Boot, requisitos de RAM/USB y enlace a la evidencia de compatibilidad.
- Checksum upstream opcional (SHA-256/SHA-512) con su fuente; firma upstream opcional con formato, archivo, ancla de confianza e identidad declarada del firmante.
- Identificador de licencia, enlace a la licencia y política de distribución; una declaración de redistribución aprobada requiere evidencia y fecha de revisión.
- Estado de catálogo candidate/review_required/blocked; un medio bloqueado exige motivos explícitos.
- Limitaciones declaradas.

## Separación de pruebas y confianza

Son controles independientes:

1. **Contrato válido:** estructura, campos, URLs, rutas y consistencia semántica aceptados. No prueba origen ni actualidad.
2. **TUF autenticado:** el root anclado por una vía independiente y el replay de metadata autentican el manifiesto y el target exacto de la ISO. La verificación de cada target comprueba hashes y longitud del catálogo firmado. Un manifiesto no puede fijar su propio hash como fuente de confianza.
3. **Checksum upstream:** se compara solo con el checksum publicado por el proyecto en su fuente admitida. Si el checksum procede del mismo canal no autenticado que el ISO, no demuestra identidad del publicador.
4. **Firma upstream:** requiere implementar el formato concreto, establecer la clave/identidad por una vía independiente y verificar criptográficamente el archivo. La mera presencia de una URL de firma o fingerprint en el manifiesto no equivale a una firma validada.
5. **Licencia:** su revisión jurídica y de distribución es separada de la integridad y de la firma. Sysinternals, Hiren's y las imágenes multi-paquete no se deben tratar como un único permiso de redistribución.
6. **Compatibilidad:** una declaración del catálogo no sustituye pruebas reales de UEFI/BIOS, Secure Boot, arquitectura, controladores NVMe/VMD/RAID, hardware y Mac Intel/T2/Apple silicon.

SOPTRAZ ya tiene TrustAnchor, catálogo TUF persistente, replay offline y verificación de targets de artefactos. La siguiente integración deberá reutilizar esas raíces y políticas, pero necesita un tipo de target de medio no ejecutable, con límites de tamaño propios y validación de rutas/identidad del target. No se crea un segundo esquema criptográfico ni se acepta confianza TOFU.

## Límites de esta entrega

- ValidateDocument("rescue-media", raw) valida solo el contrato.
- No hace HTTP, DNS, sockets ni descarga ningún recurso.
- No ejecuta GPG, minisign, Sigstore ni herramientas externas.
- No instala ni extrae el asset.
- No considera aprobado el catálogo de ejemplo: example.invalid es un fixture reservado y no apunta a un proyecto real.
- No habilita Tool Packs, runner de procesos, creación de USB, particionado, borrado ni escritura en discos.

## Ejemplo y pruebas

El fixture examples/contracts/rescue-media-manifest.example.json utiliza URLs .invalid intencionales; no se debe interpretar como un medio disponible.

Las pruebas rechazan traversal de rutas, URLs con credenciales, redistribución sin evidencia y fecha, checksum truncado, medios bloqueados sin explicación y arquitecturas repetidas. El validador general continúa usando JSON estricto y esquemas embebidos, sin referencias remotas.

## Corte de validación R2a — 2026-12-16

La cabeza `c3e6afde41ed2153631e11ef2d7d946fa20fc4c6` obtuvo:

- **CI general: 7/7** — Windows, Ubuntu, macOS Apple Silicon, macOS Intel, race detector, fuzzing/auditoría e higiene de ramas.
- **Desktop: 4/4** — Windows, Ubuntu, macOS Apple Silicon e Intel.

La suite adicional endureció las pruebas: los reemplazos de fixture exigen una coincidencia exacta, se rechazan SHA-512 truncados, fechas inválidas de revisión de licencia, distribución prohibida sin bloqueo y combinaciones ambiguas de `unknown` con sistemas operativos o firmware específicos.

Esto acredita la validación automatizada del contrato y la compilación multiplataforma. No demuestra que una ISO concreta sea auténtica, legalmente redistribuible o compatible con un equipo físico.

## R2b — diseño TUF separado para medios

La siguiente etapa queda especificada en [ADR-0029](../decisions/ADR-0029-tuf-rescue-media-targets.md). El diseño vincula el manifiesto y la imagen mediante dos targets autenticados, de forma que ambos deban resolverse desde la misma generación TUF. Los medios permanecen separados de los ejecutables y del resolver `artifact`.

La rama también incorpora el contrato estricto `rescue-media-target-binding` v1 para la estructura del vínculo en `targets.custom`: identidad del medio, versión SemVer y ruta canónica del manifiesto. Su validador comprueba únicamente forma y consistencia interna; **no verifica firmas TUF, roles delegados, existencia del target ni que manifiesto e imagen pertenezcan a la misma generación**.

**R2b, cuando se implemente tras cerrar M1.4, autenticará metadata TUF; no descargará ni verificará por sí solo los bytes de una ISO.** Los hashes y la longitud de la metadata firmada describen el target, pero no prueban que una copia local o descargada coincida hasta verificar sus bytes en una etapa posterior.

La integración operativa sigue bloqueada por M1.4/Issue #5, que permanece abierto. Hasta su aceptación no se habilitan adquisición HTTP, importación/materialización de imágenes, ejecución ni escritura USB.

## Próxima secuencia

1. Implementar el vínculo entre targets TUF de manifiesto e imagen conforme a ADR-0029, solo tras aceptar M1.4.
2. Implementar límites de tamaño para grandes imágenes, soporte de hashes declarados por TUF, y replay offline usando la misma referencia temporal aceptada.
3. Añadir verificación upstream por familia de formatos/llaves, sin asumir que todas las fuentes usan OpenPGP.
4. Revisar licencia y condiciones por release; no usar un permiso global para un ISO con componentes de terceros.
5. Recién después, preparar el plan de importación USB con selección inequívoca del dispositivo y amenaza de borrado separada.



## Versiones del manifiesto y del vínculo TUF

`manifestVersion` y `version` usan SemVer 2.0.0 estricto: los tres componentes principales no admiten ceros iniciales; los identificadores numéricos de pre-lanzamiento tampoco; los segmentos vacíos de pre-lanzamiento o metadata de compilación se rechazan. La metadata de compilación puede contener identificadores numéricos con ceros iniciales, conforme a SemVer. La ruta del manifiesto se construye con la versión exacta y no normaliza ni reescribe sus identificadores.

Esta validación es sintáctica. No determina si una versión es más reciente, confiable, compatible o apta para distribución.
