# Rescue Readiness — clasificación inicial de averías

**Estado:** primera implementación CLI en rama de trabajo. Es una guía estructurada; no es diagnóstico físico, preparador USB ni motor de reparación.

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
| \`no-boot\` | El sistema operativo no llega a iniciar desde firmware | WinRE/WinPE/Hiren's, SystemRescue, medio ARM64 oficial o Recovery de Apple según sistema |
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

No descarga imágenes, no crea USB, no consulta discos, no inspecciona Windows offline, no inicia DFU, no descifra volúmenes ni repara sistemas.

El siguiente tramo es integrar la misma guía en Desktop y diseñar un catálogo de medios. El preparador USB depende de M1.4/TUF, política de licencias y pruebas de seguridad de medios; la ejecución externa depende de M1.5/#121; GNU ddrescue depende de #136 y ensayos de laboratorio.

## Conectividad desde la propia máquina averiada

En el escenario Windows x64 sin arranque, el informe incorpora **SystemRescue Live como opción complementaria** a WinRE/WinPE. La finalidad es arrancar Linux en el mismo equipo, usar NetworkManager para conectarse cuando el adaptador esté soportado, abrir un navegador y consultar o descargar recursos oficiales.

La separación es importante:

- **WinRE/WinPE:** trabajo nativo de Windows, análisis offline y servicing. WinPE estándar no ofrece conectividad Wi-Fi general; planificar Ethernet.
- **SystemRescue Online Rescue:** conectividad, navegador, consulta y descarga. No sustituye DISM/SFC ni es un entorno Windows.
- **Wi-Fi:** depende del chipset, firmware y driver Linux; no hay garantía universal. Ethernet, USB-Ethernet o tethering USB pueden servir como alternativa solo si el adaptador y el kernel los soportan.
- **Seguridad:** no registrar contraseñas Wi-Fi ni claves de cifrado. Los drivers deben obtenerse desde el fabricante/catálogo oficial y validarse por hardware ID, arquitectura, versión y firma.

La recomendación aparece solo para x64; no presenta la ISO amd64 de SystemRescue como medio ARM64. El informe continúa siendo declarativo: no detecta conectividad real, no descarga archivos, no crea particiones ni prepara el USB. La zona compartida entre entornos está diseñada, pero aún requiere implementación y pruebas físicas.
