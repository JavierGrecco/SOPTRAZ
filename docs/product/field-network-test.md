# Prueba de conectividad TCP de Field

Comando: soptraz network-test  
Estado: implementación en revisión; prueba activa de alcance único.

## Uso

~~~sh
# Probar un equipo o gateway de la red local sin depender de DNS
go run ./cmd/soptraz network-test --target 192.168.1.1:443

# Probar un servicio por nombre: incluye la resolución DNS del sistema
go run ./cmd/soptraz network-test --target example.com:443

# Ampliar el límite de espera de forma acotada y exportar JSON
go run ./cmd/soptraz network-test --target 192.168.1.1:443 --timeout 5s --json
~~~

## Comportamiento

- Exige que el técnico indique un único host:puerto.
- El timeout total admitido va de 500 ms a 10 s; por defecto son 3 s.
- Si se indica una IP literal, omite DNS.
- Si se indica un nombre, hace una resolución mediante el resolver configurado en el sistema.
- Realiza exactamente un intento TCP contra la primera dirección que devuelve el resolver.
- Informa por separado el resultado DNS y el resultado TCP, con tiempos y códigos de error estables.
- Limita a ocho las direcciones DNS que muestra el informe.
- Cierra la conexión inmediatamente después del handshake; no envía datos de aplicación.

## Límites de seguridad

- No hace escaneo de puertos, barridos de rangos, reintentos ni pruebas paralelas.
- No prueba destinos por iniciativa propia: requiere un destino explícito.
- No cambia DNS, proxy, firewall, rutas ni otras configuraciones.
- No necesita servicios cloud ni una API externa. Puede probar destinos de la LAN incluso cuando Internet no está disponible; la resolución por nombre sí depende de DNS.
- La prueba es activa y genera tráfico hacia el destino elegido. El técnico debe tener autorización para probarlo.
- Un TCP conectado solo demuestra que pudo establecerse el handshake en ese momento; no acredita salud de la aplicación, TLS, autenticación ni disponibilidad sostenida.

La salida JSON tiene versión de esquema y puede asociarse más adelante a una intervención local. No incluye credenciales ni datos del sistema que no sean necesarios para esta prueba.
