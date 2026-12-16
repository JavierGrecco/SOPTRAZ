# Field Rescue — contrato y catálogo de medios (R2a)

**Estado:** contrato de catálogo y validación local estructural/semántica. No hay adquisición de ISO, verificación ejecutable de firmas upstream, importación TUF específica para medios, descarga, escritura USB ni aprobación de licencias.

## Por qué existe un contrato separado

El descriptor artifact v1 modela un artefacto instalado y ejecutable: exige una combinación de plataforma para resolverlo en el host y limita el tamaño a 512 MiB. El manifiesto de Tool Packs describe herramientas y perfiles de proceso. Ninguno describe correctamente una ISO de varios GiB que arranca una arquitectura/firmware distintos del equipo que la prepara.

Por eso los medios arrancables usan rescue-media-manifest v1, sin reutilizar el contrato de ejecutables ni el catálogo de Tool Packs.

## Qué contiene el contrato

- Identidad y versión del registro de medio; tipo de imagen o entorno.
- Proyecto upstream, release, versión, nombre de asset y URL HTTPS exacta.
- Ruta del target independiente dentro del espacio TUF rescue/media/.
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

## Próxima secuencia

1. Vincular manifiesto y archivo de medio como targets TUF distintos y autenticados.
2. Implementar límites de tamaño para grandes imágenes, soporte de hashes declarados por TUF, y replay offline usando la misma referencia temporal aceptada.
3. Añadir verificación upstream por familia de formatos/llaves, sin asumir que todas las fuentes usan OpenPGP.
4. Revisar licencia y condiciones por release; no usar un permiso global para un ISO con componentes de terceros.
5. Recién después, preparar el plan de importación USB con selección inequívoca del dispositivo y amenaza de borrado separada.

