# Rescue Readiness — clasificación inicial de averías

**Estado:** CLI + Toolbox Desktop implementados en la rama de trabajo, con motor Go compartido y binding Wails/React. La cabeza `32dc8f7` aprobó CI general **7/7** y Desktop **4/4**. Es orientación estructurada, no diagnóstico físico, preparador USB ni motor de reparación; todavía no está integrada en `main` ni validada en hardware de campo.

## Comando de uso

\`\`\`sh
soptraz rescue-readiness --scenario no-boot --os windows --arch x64 --data preserve --encryption bitlocker
soptraz rescue-readiness --scenario boot-loop --os windows --arch x64 --data preserve --encryption bitlocker
soptraz rescue-readiness --scenario no-power --json
soptraz rescue-readiness --scenario storage-failure --data preserve --json
\`\`\`

## Escenarios

| Valor | Interpretación | Ruta |
|---|---|---|
| \`no-power\` | Sin señales de alimentación | Comprobaciones externas y procedimiento OEM; no sugiere USB |
| \`no-post\` | Recibe alimentación, no completa POST | Códigos OEM, RAM y diagnóstico preboot |
| \`no-display\` | No hay imagen visible | Diferencia pantalla/salida gráfica de fallo POST |
| \`boot-loop\` | El sistema comienza a cargar, pero reinicia o vuelve repetidamente a recuperación | WinRE/Modo seguro, kernel anterior o Modo seguro de macOS; registra el último cambio conocido |
| \`no-boot\` | El sistema operativo no llega a iniciar desde firmware | Windows: WinRE/WinPE y Hiren's PE x64 opcional para conectividad; Linux: medio Live oficial; macOS: Recovery de Apple; ARM64 según soporte del fabricante |
| \`storage-failure\` | Sospecha de falla del disco | Preservación primero y detención de reparaciones sobre el origen |

## Propiedades

El comando se ejecuta desde la PC del técnico. El sistema y arquitectura son los del **equipo averiado**, declarados mediante argumentos; no se infieren desde el equipo donde corre el CLI.

- BitLocker solo se acepta con Windows, FileVault con macOS y LUKS con Linux.
- Hiren's PE se ofrece solo como opcional para Windows x64; no se recomienda para ARM64 ni macOS.
- SystemRescue se ofrece para Linux x64; ARM64 debe utilizar un medio oficial de la distribución compatible.
- macOS usa Recovery/Apple Diagnostics; DFU aparece solo como condicional, Revive antes de Restore.
- No-power no recomienda medio arrancable. No-display no se clasifica automáticamente como fallo POST.
- Boot-loop se separa de no-boot: primero usa recuperación nativa y pruebas observacionales; no recomienda reinstalar, borrar, cambiar firmware ni ejecutar reparaciones masivas.
- Una falla de almacenamiento pone la preservación primero y desaconseja usar imaging general como recuperación de discos físicamente inestables.
- Ante batería hinchada, líquido, humo/olor, calor anormal o daño eléctrico, el estado pasa a detener y derivar.

La prioridad \`reinstall\` no equivale a autorización para borrar. Las claves BitLocker/FileVault/LUKS no se reciben ni almacenan.

## Límites declarados

El informe declara siempre:
- \`usb_write_enabled=false\`
- \`external_tools_invoked=false\`
- \`disk_writes_enabled=false\`
- \`mutations_applied=false\`

No descarga imágenes, no crea USB, no lee sectores ni contenido de archivos, no inspecciona hives/EVTX offline, no inicia DFU, no descifra volúmenes ni repara sistemas. El comando separado `windows-offline-discovery` solo enumera metadatos de volúmenes y comprueba la presencia de archivos indicadores; no forma parte de `rescue-readiness`.

La guía ya está integrada en Toolbox Desktop y validada por CI; no debe duplicarse la lógica en React. R2a añade el contrato estricto `rescue-media-manifest` v1 y R2b define el sobre tipado `rescue-media-target-binding` v1. Estos validadores comprueban estructura, no confianza ni bytes. La integración TUF operativa sigue bloqueada por M1.4/Issue #5 (abierto): no descargar ni materializar medios hasta aceptar root de producción, replay/delegaciones, frescura temporal y persistencia anti-rollback. El preparador USB requiere además política de licencias y pruebas de seguridad de medios; la ejecución externa depende de M1.5/#121; GNU ddrescue depende de #136 y ensayos de laboratorio.

## Conectividad desde la propia máquina averiada

Cuando Windows no inicia y esa computadora es la única disponible, la ruta Windows x64 ofrece alternativas distintas según el trabajo:

- **WinRE:** primera opción para recuperación nativa, reparación de inicio y Modo seguro. Puede usar Ethernet o Wi-Fi en flujos de recuperación compatibles (perfiles preconfigurados, perfiles guardados elegibles o selección manual); no mantiene una conexión general siempre activa y no debe asumirse que trae un navegador.
- **WinPE propio de SOPTRAZ:** futuro entorno mínimo para diagnóstico offline y mantenimiento Windows. Ethernet será la ruta base; Microsoft no soporta Wi-Fi general en WinPE. Incluir un driver WLAN no cambia ese límite.
- **Hiren's BootCD PE x64:** medio externo opcional cuando se necesita navegador y red de propósito general para consultar documentación y descargar recursos desde la misma PC. Se obtiene únicamente desde su fuente oficial; SOPTRAZ no lo reempaqueta ni redistribuye. La conectividad depende del adaptador y los drivers.
- **Alternativas cableadas/USB:** USB-Ethernet con driver compatible. El tethering USB puede funcionar si el teléfono expone RNDIS y el medio contiene `WinPE-RNDIS`; debe probarse con el modelo real y no es universal. Hiren's PE actual es x64 y no debe recomendarse para Windows ARM64.
- **Descargas seguras:** guardar archivos en staging del USB, no en el disco interno averiado por defecto. Antes de usarlos, comprobar procedencia, firma cuando exista, hardware ID, arquitectura y versión. La descarga no ejecuta instaladores automáticamente.
- **Privacidad:** no guardar contraseñas Wi-Fi, claves BitLocker ni secretos en informes o registros. El desbloqueo BitLocker requiere credencial legítima del propietario/organización.

**Estado real:** `rescue-readiness` solo recomienda y documenta esta ruta; todavía no crea el medio, no prepara staging, no administra redes, no descarga paquetes ni instala controladores. La compatibilidad Wi-Fi debe probarse en hardware representativo. La preparación del USB y cualquier operación de escritura siguen sujetas a las puertas de confianza, licencias y laboratorio.
