# Informe local de errores de dispositivos

**Comando:** `soptraz device-errors-report [--limit 1..100] [--json]`  
**Estado:** integrada en `main` por PR #133. La consulta nativa de códigos PnP está disponible en Windows; otros sistemas conservan estado no soportado.  
**Modo:** solo lectura.

## Qué consulta

En Windows enumera dispositivos Plug and Play presentes mediante SetupAPI (`SetupDiGetClassDevsW` con `DIGCF_ALLCLASSES | DIGCF_PRESENT`) y lee el código de problema de la propiedad del sistema `DEVPKEY_Device_ProblemCode`. Para presentar cada hallazgo usa únicamente el nombre visible y la clase del dispositivo.

La propiedad de código de problema es de solo lectura. Su clave es `{4340A6C5-93FA-4706-972C-7B648008A5A7}` con PID `3` y tipo `DEVPROP_TYPE_INT32`, según Microsoft. Los códigos corresponden a `CM_PROB_*`; SOPTRAZ incluye explicaciones en español para los códigos documentados y conserva el valor numérico si aparece uno todavía no catalogado. La explicación ayuda a orientar el diagnóstico, pero no identifica la causa raíz ni recomienda instalar un controlador automáticamente.

## Uso

```sh
go run ./cmd/soptraz device-errors-report
go run ./cmd/soptraz device-errors-report --limit 25
go run ./cmd/soptraz device-errors-report --json
```

El adaptador inspecciona como máximo 4.096 dispositivos por captura. La salida predeterminada muestra hasta 50 incidencias, configurable entre 1 y 100. El timeout de la CLI es de 12 segundos.

## Cobertura y límites

| Plataforma | Cobertura |
|---|---|
| Windows | SetupAPI/propiedades PnP de dispositivos presentes; códigos de problema |
| Linux | `unsupported`; no se simula un Device Manager |
| macOS | `unsupported`; no se infieren errores desde nombres de procesos ni mensajes no estructurados |

La enumeración solo incluye dispositivos presentes en el host en el momento de captura. No incluye dispositivos desconectados, no representa todos los eventos históricos ni sustituye el Visor de eventos. Si Windows no permite consultar una propiedad o interrumpe el recorrido, el informe se marca parcial y cuenta las advertencias.

No recopila IDs de instancia PnP, hardware IDs, números de serie, rutas de controladores, versiones de INF, ubicación física, claves de Registro ni datos de usuario. Los nombres visibles y las clases pueden variar por idioma y fabricante.

## Acciones prohibidas

El comando no instala, elimina, habilita, deshabilita, actualiza ni revierte controladores. No modifica dispositivos, Registro, servicios, políticas, firmware o Windows Update. No invoca PowerShell, WMI, pnputil, Device Manager ni herramientas externas. No requiere elevación automática.

## Interpretación

El código de problema es el estado informado por Windows para ese nodo PnP. Por ejemplo, el código 10 señala que el dispositivo no pudo iniciarse, pero no determina cuál de los controladores o componentes de su pila falló. Un resultado sin incidencias significa que no se recibieron códigos de problema para los dispositivos presentes que la API pudo consultar; no es una certificación general de salud del hardware ni de todos los drivers instalados.

## Validación

- Tests de dominio cubren estados de colección, códigos conocidos/desconocidos, sanitización, orden y límites.
- Test nativo Windows consulta PnP real del runner, con timeout y límite pequeño.
- CI Windows/macOS/Linux comprueba el provider Windows y el fallback unsupported de los otros sistemas.

Referencias oficiales: [enumerar dispositivos instalados](https://learn.microsoft.com/es-es/windows-hardware/drivers/install/enumerating-installed-devices), [propiedad de código de problema](https://learn.microsoft.com/es-es/windows-hardware/drivers/install/devpkey-device-problemcode), [SetupDiGetDevicePropertyW](https://learn.microsoft.com/en-us/windows/win32/api/setupapi/nf-setupapi-setupdigetdevicepropertyw), [códigos del Administrador de dispositivos](https://learn.microsoft.com/es-es/windows-hardware/drivers/install/device-manager-error-messages).

**Esta herramienta no repara drivers.** Solo presenta los códigos que Windows expone y deja la decisión al técnico.
