# Prevalidación del rescate de discos

**Estado:** primera capa de validación documental en el PR #133. No es un motor de rescate ni habilita ejecución.

## Comando

```sh
soptraz recovery-plan --input plan-rescate.json
soptraz recovery-plan --input plan-rescate.json --json
```

El comando revisa un documento JSON local, limita su tamaño, rechaza enlaces simbólicos en el propio archivo de entrada y valida los campos de la sesión. Su salida puede ser:

- `blocked`: se detectó una condición que impide continuar con el plan.
- `review_required`: no se detectaron contradicciones en los datos declarados, pero sigue siendo obligatorio revisar la identidad y el destino con adaptadores nativos.

**`review_required` no significa “listo para ejecutar”.** En esta etapa los identificadores estables, la capacidad y el espacio libre son declarados por el técnico. SOPTRAZ no consulta el disco, no mide el espacio, no abre dispositivos y no verifica que esas declaraciones describan el hardware real.

## Contrato de entrada

Ejemplo ilustrativo; sustituir los valores por los del caso. La carpeta de destino y la carpeta del caso deben existir. El identificador debe representar el dispositivo físico o volumen identificado por el técnico, no solo un nombre de ruta que pueda cambiar al reconectar.

```json
{
  "schema_version": "1.0.0",
  "mode": "new",
  "source": {
    "stable_id": "wwn:IDENTIFICADOR-ORIGEN",
    "device_path": "/dev/disk/by-id/IDENTIFICADOR-ORIGEN",
    "capacity_bytes": 1000204886016
  },
  "destination": {
    "stable_id": "filesystem:IDENTIFICADOR-DESTINO",
    "root_path": "/mnt/rescates",
    "available_bytes": 2000000000000
  },
  "image_path": "/mnt/rescates/caso-001/origen.img",
  "mapfile_path": "/mnt/rescates/caso-001/origen.map"
}
```

En sistemas donde la API no usa rutas POSIX, `device_path` debe expresarse con la convención nativa del host. Este documento no implica que todas las plataformas ya dispongan de un proveedor que pueda validar esa ruta.

### Modo nuevo

- La imagen, el mapfile y `mapfile.bak` no deben existir: el planificador evita recomendar una sobrescritura.
- La imagen y el mapfile deben estar dentro de la carpeta raíz del destino.
- Se exige espacio declarado equivalente al tamaño completo del origen más una reserva mínima de 64 MiB.
- El destino debe declarar una identidad distinta de la del origen.
- La carpeta raíz y la carpeta de salida deben existir como directorios reales y no ser enlaces simbólicos.

### Modo reanudación

Además de los campos anteriores, usar `"mode": "resume"` e incluir `expected_source_stable_id` y `expected_destination_stable_id`, copiados del registro previo de la misma sesión. Los valores actuales deben coincidir con ambos identificadores esperados. La imagen y el mapfile deben existir como archivos regulares y el mapfile no puede estar vacío.

El planificador no analiza todavía la gramática ni la coherencia interna del mapfile, no calcula su hash, no confirma que pertenezca a esa imagen y no garantiza que sea seguro reutilizarlo. La salida solo identifica un candidato que necesita revisión.

## Qué valida y qué no

| Control | Estado en esta capa |
|---|---|
| Colisión declarada de identidad origen/destino | Bloquea |
| Imagen y mapfile fuera del destino | Bloquea |
| Colisión entre imagen, mapfile y copia `.bak` | Bloquea |
| Archivos existentes en modo nuevo | Bloquea |
| Archivos ausentes o mapfile vacío al reanudar | Bloquea |
| Espacio libre declarado insuficiente | Bloquea |
| Identidad física consultada por API nativa | Pendiente |
| Espacio libre medido en el volumen real | Pendiente |
| Apertura del origen con acceso exclusivamente de lectura | Pendiente |
| Recorrido sin enlaces/reparse points y revalidación por handle | Pendiente |
| Validación del mapfile con `ddrescuelog` y vinculación a la imagen | Pendiente |
| Ejecución confinada, cancelación, límites y auditoría | Deshabilitada |

La salida JSON declara explícitamente `native_identity_verified=false`, `free_space_verified=false`, `execution_enabled=false`, `tool_invoked=false` y `mutations_applied=false`. No incluye los identificadores aportados en la respuesta, para no volver a exponer valores que podrían contener seriales.

## Restricción de GNU ddrescue

La primera integración operativa, cuando supere los gates, tendrá como único destino una **imagen en archivo regular** dentro de otro medio físico. No se habilitará el clonado directo a un segundo disco ni se generará la opción `--force`.

El mapfile es imprescindible para reanudar una recuperación interrumpida; GNU ddrescue también puede crear una copia `.bak` del mapfile al actualizarlo. No debe reutilizarse un mapfile de otro caso y, después de reconectar dispositivos o reiniciar, hay que volver a identificar el origen y el destino. Véase el [manual oficial de GNU ddrescue](https://www.gnu.org/software/ddrescue/manual/ddrescue_manual.html).

En la siguiente etapa se evaluará la adquisición nativa de identidad y capacidad por plataforma, y el uso de `ddrescuelog` para validar el estado del mapfile. La herramienta deberá llegar desde un paquete verificado con versión y hash fijados; no se buscará por `PATH` ni se descargará en el equipo del cliente.

## Camino para habilitar ejecución

1. Adaptador Linux: identidad persistente de disco, tamaño real, relación entre volumen destino y dispositivo físico, y acceso de lectura por descriptor. No usar solo `/dev/sdX`.
2. Adaptador macOS: identidad mediante APIs públicas de almacenamiento, vínculo entre `/dev/diskN` y el medio físico, manejo de `/dev/rdiskN`, permisos y validación nativa en Apple Silicon e Intel.
3. Windows: decidir entre un entorno de rescate Linux/WinPE soportado o una integración nativa auditada. No usar WSL como sustituto automático del acceso físico al disco.
4. Revalidación inmediatamente antes de cada inicio/reanudación: identidad, capacidad, conectividad, destino, espacio, imagen y mapfile.
5. Ejecución mínima: origen abierto en solo lectura, destino como archivo regular, mapfile en el mismo medio de destino, una pasada inicial sin reintentos ilimitados, límites y cancelación controlada.
6. Pruebas de laboratorio con discos de ensayo, desconexión durante la lectura, falta de espacio, pérdida de energía, reanudación, cambio de orden de dispositivos y colisiones intencionales de origen/destino.
7. Revisión independiente y CI nativa por sistema/arquitectura. No activar rescates automáticos ni reparar el origen.

